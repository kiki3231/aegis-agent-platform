package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.security.SessionAccess;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatCommandService.ChatCommandException;
import com.agentplatform.admin.service.chat.ChatCommandService.PreparedChat;
import com.agentplatform.admin.service.chat.ChatCommandService.SessionLease;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import io.grpc.Context;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Qualifier;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.security.core.Authentication;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.stereotype.Service;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.Semaphore;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

/**
 * Chat 编排入口（异步非阻塞 SSE 模型）：
 * - 在途上限由 Semaphore(maxInFlight，默认 1000) 控制，不再被阻塞线程数（原 96）卡死；
 * - 短时 DB 准备/落库任务走有界 chatExecutor，gRPC 流式等待阶段 0 线程占用；
 * - SseEmitter 断连/超时通过 CancellableContext 级联取消上游 gRPC 流。
 */
@Service
public class ChatBridgeService {

    private static final Logger log = LoggerFactory.getLogger(ChatBridgeService.class);

    private final ChatCommandService commandService;
    private final ChatGrpcClient grpcClient;
    private final ChatSseRelay sseRelay;
    private final ExecutorService chatExecutor;
    private final Semaphore inFlightGate;

    public ChatBridgeService(ChatCommandService commandService,
                             ChatGrpcClient grpcClient,
                             ChatSseRelay sseRelay,
                             @Qualifier("chatExecutor") ExecutorService chatExecutor,
                             @Value("${agent.chat.max-in-flight:1000}") int maxInFlight) {
        this.commandService = commandService;
        this.grpcClient = grpcClient;
        this.sseRelay = sseRelay;
        this.chatExecutor = chatExecutor;
        this.inFlightGate = new Semaphore(Math.max(1, maxInFlight));
    }

    public SseEmitter chat(ChatRequest req) {
        SseEmitter emitter = new SseEmitter(160_000L);
        if (!inFlightGate.tryAcquire()) {
            sseRelay.completeWithError(emitter, "OVERLOADED", "chat in-flight limit reached");
            return emitter;
        }
        Authentication authentication = SecurityContextHolder.getContext().getAuthentication();
        String authUserId = SessionAccess.userId(authentication);
        boolean admin = SessionAccess.isAdmin(authentication);
        Context.CancellableContext cancellableContext = Context.current().withCancellation();
        AtomicBoolean released = new AtomicBoolean(false);
        Runnable releaseGate = () -> {
            if (released.compareAndSet(false, true)) {
                inFlightGate.release();
                cancellableContext.close();
            }
        };

        emitter.onCompletion(() -> {
            cancellableContext.cancel(null);
            releaseGate.run();
        });
        emitter.onTimeout(() -> {
            cancellableContext.cancel(new IllegalStateException("SSE timeout"));
            releaseGate.run();
        });
        emitter.onError(ex -> {
            cancellableContext.cancel(ex);
            releaseGate.run();
        });

        try {
            chatExecutor.execute(() -> prepareAndStream(req, authUserId, admin, emitter, cancellableContext, releaseGate));
        } catch (RejectedExecutionException ex) {
            cancellableContext.cancel(ex);
            releaseGate.run();
            sseRelay.completeWithError(emitter, "OVERLOADED", "chat executor saturated");
        }
        return emitter;
    }

    private void prepareAndStream(ChatRequest req,
                                  String authUserId,
                                  boolean admin,
                                  SseEmitter emitter,
                                  Context.CancellableContext cancellableContext,
                                  Runnable releaseGate) {
        PreparedChat prepared;
        AtomicReference<SessionLease> acquiredLease = new AtomicReference<>();
        Runnable closeLease = () -> {
            SessionLease lease = acquiredLease.get();
            if (lease != null) {
                lease.stopRenewal();
                dispatchAsync(lease::close);
            }
        };
        try {
            SessionLease lease = commandService.acquireSession(req, authUserId, admin, () -> {
                try {
                    sseRelay.completeWithError(emitter, "SESSION_LOCK_LOST", "会话锁已失效，请稍后重试");
                } finally {
                    cancellableContext.cancel(new IllegalStateException("session lock lost"));
                    releaseGate.run();
                }
            });
            acquiredLease.set(lease);
            cancellableContext.addListener(ignored -> closeLease.run(), Runnable::run);
            if (cancellableContext.isCancelled()) {
                closeLease.run();
                releaseGate.run();
                return;
            }
            prepared = commandService.prepare(req, authUserId, lease);
        } catch (ChatCommandException e) {
            closeLease.run();
            if (!cancellableContext.isCancelled()) {
                sseRelay.completeWithError(emitter, e.getCode(), e.getMessage());
            }
            releaseGate.run();
            return;
        } catch (Exception e) {
            closeLease.run();
            log.error("chat_prepare_failed", e);
            sseRelay.completeWithError(emitter, "INTERNAL", e.getMessage());
            releaseGate.run();
            return;
        }

        final String persistSessionId = prepared.sessionId();
        final String persistTraceId = prepared.traceId();
        final AtomicBoolean cleaned = new AtomicBoolean(false);
        Runnable cleanupAll = () -> {
            if (cleaned.compareAndSet(false, true)) releaseGate.run();
        };

        // 单会话严格有序的异步落库链（TOOL_CALL -> TOOL_RESULT -> assistant），不阻塞 Netty event-loop
        AtomicReference<CompletableFuture<Void>> persistChain =
                new AtomicReference<>(CompletableFuture.completedFuture(null));
        Consumer<AgentEvent> persist = prepared.resume()
                ? null
                : event -> {
                    if (event.getAgentName() == null || event.getAgentName().isBlank()) {
                        if (event.getType() == AgentEvent.EventType.TOOL_CALL
                                || event.getType() == AgentEvent.EventType.TOOL_RESULT) {
                            persistChain.updateAndGet(prev -> prev.thenRunAsync(() ->
                                    commandService.persistReactEvent(persistSessionId, event, persistTraceId), this::dispatchAsync)
                                    .exceptionally(ex -> {
                                        log.error("react_event_async_persist_failed err={}", ex.toString());
                                        return null;
                                    }));
                        }
                    }
                };

        try {
            if (cancellableContext.isCancelled()) {
                cleanupAll.run();
                return;
            }
            sseRelay.sendSession(emitter, persistSessionId);
            grpcClient.streamChatAsync(
                prepared.request(),
                authUserId,
                emitter,
                cancellableContext,
                persist,
                answer -> persistChain.get().whenCompleteAsync((ignored, ex) -> {
                    try {
                        boolean completed = commandService.saveCompletedAssistant(prepared, answer);
                        if (!cancellableContext.isCancelled()) {
                            if (completed) sseRelay.sendStreamComplete(emitter);
                            emitter.complete();
                        }
                    } catch (Exception e) {
                        log.warn("chat_finalize_failed session={} err={}", persistSessionId, e.getMessage());
                        sseRelay.completeWithError(emitter, "INTERNAL", e.getMessage());
                    } finally {
                        cleanupAll.run();
                    }
                }, this::dispatchAsync),
                err -> persistChain.get().whenCompleteAsync((ignored, ex) -> {
                    try {
                        commandService.saveCompletedAssistant(prepared, null);
                    } catch (Exception e) {
                        log.error("chat_reconcile_failed session={} err={}", persistSessionId, e.toString());
                    } finally {
                        try {
                            if (!cancellableContext.isCancelled()) {
                                sseRelay.completeWithError(emitter, "INTERNAL", err.getMessage());
                            }
                        } finally {
                            cleanupAll.run();
                        }
                    }
                }, this::dispatchAsync)
            );
        } catch (Exception e) {
            try {
                if (!cancellableContext.isCancelled()) {
                    sseRelay.completeWithError(emitter, "INTERNAL", e.getMessage());
                }
            } finally {
                cleanupAll.run();
            }
        }
    }

    private void dispatchAsync(Runnable task) {
        try {
            chatExecutor.execute(task);
        } catch (RejectedExecutionException e) {
            log.warn("chat_async_task_rejected_running_inline");
            task.run();
        }
    }

    int availableInFlightPermits() {
        return inFlightGate.availablePermits();
    }
}
