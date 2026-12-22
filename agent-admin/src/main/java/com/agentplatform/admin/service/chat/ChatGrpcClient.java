package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.grpc.AgentEngineGrpc;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.grpc.SessionRef;
import com.agentplatform.admin.grpc.ToolConfirmation;
import io.grpc.Context;
import io.grpc.ManagedChannel;
import io.grpc.Metadata;
import io.grpc.stub.MetadataUtils;
import io.grpc.stub.StreamObserver;
import jakarta.annotation.PreDestroy;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Component;
import org.springframework.web.server.ResponseStatusException;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.concurrent.Executors;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

/**
 * 引擎 gRPC Chat 流客户端：纯异步非阻塞回调模型（不再为每条 SSE 长连接阻塞 OS 线程）。
 * 支持 CancellableContext 级联取消、x-user-id metadata 透传及统一调度超时。
 */
@Component
public class ChatGrpcClient {

    private static final Logger log = LoggerFactory.getLogger(ChatGrpcClient.class);
    private static final Metadata.Key<String> USER_ID_HEADER =
            Metadata.Key.of("x-user-id", Metadata.ASCII_STRING_MARSHALLER);

    private final ChatSseRelay sseRelay;
    private final AgentEngineGrpc.AgentEngineStub asyncStub;
    private final AgentEngineGrpc.AgentEngineBlockingStub blockingStub;
    private final long streamTimeoutSeconds;
    private final ScheduledExecutorService timeoutScheduler;

    public ChatGrpcClient(ManagedChannel channel,
                          ChatSseRelay sseRelay,
                          @Value("${agent.engine.grpc-stream-timeout-seconds:150}") long streamTimeoutSeconds) {
        this.sseRelay = sseRelay;
        this.asyncStub = AgentEngineGrpc.newStub(channel);
        this.blockingStub = AgentEngineGrpc.newBlockingStub(channel);
        this.streamTimeoutSeconds = streamTimeoutSeconds > 0 ? streamTimeoutSeconds : 150;
        this.timeoutScheduler = Executors.newSingleThreadScheduledExecutor(r -> {
            Thread t = new Thread(r, "grpc-stream-timeout");
            t.setDaemon(true);
            return t;
        });
    }

    @PreDestroy
    void shutdown() {
        timeoutScheduler.shutdownNow();
    }

    /**
     * 异步订阅引擎事件流并转发 SSE；立即返回，不阻塞调用线程。
     * 所有终态（完成/错误/超时/断连）都严格触发一次 onDone 或 onError 回调。
     */
    public void streamChatAsync(AgentRequest request,
                                String userId,
                                SseEmitter emitter,
                                Context.CancellableContext cancellableContext,
                                Consumer<AgentEvent> onEvent,
                                Consumer<String> onDone,
                                Consumer<Throwable> onError) {
        AtomicReference<String> finalAnswer = new AtomicReference<>("");
        AtomicBoolean finished = new AtomicBoolean(false);

        AtomicReference<ScheduledFuture<?>> timeoutRef = new AtomicReference<>();
        Runnable cancelTimeout = () -> {
            ScheduledFuture<?> f = timeoutRef.getAndSet(null);
            if (f != null) {
                f.cancel(false);
            }
        };

        Runnable completeOnce = () -> {
            if (finished.compareAndSet(false, true)) {
                cancelTimeout.run();
                onDone.accept(finalAnswer.get());
            }
        };

        Consumer<Throwable> failOnce = err -> {
            if (finished.compareAndSet(false, true)) {
                cancelTimeout.run();
                onError.accept(err);
            }
        };

        // 单个轻调度线程负责全部流的超时检测，避免为每条流占用线程
        ScheduledFuture<?> timeoutTask = timeoutScheduler.schedule(() -> {
            if (!finished.get()) {
                IllegalStateException timeoutErr =
                        new IllegalStateException("引擎调用超时（" + streamTimeoutSeconds + "s）");
                cancellableContext.cancel(timeoutErr);
                failOnce.accept(timeoutErr);
            }
        }, streamTimeoutSeconds, TimeUnit.SECONDS);
        timeoutRef.set(timeoutTask);

        AgentEngineGrpc.AgentEngineStub stub = asyncStub;
        if (userId != null && !userId.isBlank()) {
            Metadata md = new Metadata();
            md.put(USER_ID_HEADER, userId);
            stub = stub.withInterceptors(MetadataUtils.newAttachHeadersInterceptor(md));
        }

        final AgentEngineGrpc.AgentEngineStub effectiveStub = stub;
        cancellableContext.run(() -> effectiveStub.chat(request, new StreamObserver<>() {
            @Override
            public void onNext(AgentEvent event) {
                if (finished.get() || Context.current().isCancelled()) {
                    return;
                }
                boolean sent = sseRelay.sendEvent(emitter, event);
                if (!sent) {
                    IllegalStateException disc = new IllegalStateException("SSE client disconnected");
                    cancellableContext.cancel(disc);
                    failOnce.accept(disc);
                    return;
                }
                String ans = sseRelay.extractFinalAnswer(event);
                if (ans != null) {
                    finalAnswer.set(ans);
                }
                if (onEvent != null) {
                    onEvent.accept(event);
                }
            }

            @Override
            public void onError(Throwable t) {
                if (!cancellableContext.isCancelled()) {
                    log.error("grpc_chat_error", t);
                }
                failOnce.accept(new IllegalStateException("引擎调用失败: " + t.getMessage(), t));
            }

            @Override
            public void onCompleted() {
                completeOnce.run();
            }
        }));
    }

    public void cancelSession(String sessionId) {
        if (sessionId == null || sessionId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "sessionId 必填");
        }
        try {
            blockingStub
                    .withDeadlineAfter(10, TimeUnit.SECONDS)
                    .cancelSession(SessionRef.newBuilder().setSessionId(sessionId.trim()).build());
        } catch (ResponseStatusException e) {
            throw e;
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_GATEWAY, "取消会话失败: " + e.getMessage(), e);
        }
    }

    public void confirmToolCall(String sessionId, String callId, boolean approved, String reason) {
        if (sessionId == null || sessionId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "sessionId 必填");
        }
        if (callId == null || callId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "callId 必填");
        }
        try {
            blockingStub
                    .withDeadlineAfter(10, TimeUnit.SECONDS)
                    .confirmToolCall(ToolConfirmation.newBuilder()
                            .setSessionId(sessionId.trim())
                            .setCallId(callId.trim())
                            .setApproved(approved)
                            .setReason(reason != null ? reason : "")
                            .build());
        } catch (ResponseStatusException e) {
            throw e;
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_GATEWAY, "确认工具调用失败: " + e.getMessage(), e);
        }
    }
}
