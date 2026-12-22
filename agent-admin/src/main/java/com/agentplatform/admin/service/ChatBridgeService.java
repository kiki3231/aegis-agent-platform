package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatCommandService.ChatCommandException;
import com.agentplatform.admin.service.chat.ChatCommandService.PreparedChat;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import io.grpc.Context;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Qualifier;
import org.springframework.stereotype.Service;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.concurrent.ExecutorService;
import java.util.concurrent.RejectedExecutionException;
import java.util.function.Consumer;

/**
 * Chat 编排入口：命令准备 → gRPC 流 → SSE 转发。
 * 绑定 SseEmitter 生命周期到 gRPC CancellableContext，客户端断连时立即取消上游执行。
 */
@Service
public class ChatBridgeService {

    private static final Logger log = LoggerFactory.getLogger(ChatBridgeService.class);

    private final ChatCommandService commandService;
    private final ChatGrpcClient grpcClient;
    private final ChatSseRelay sseRelay;
    private final ExecutorService chatExecutor;

    public ChatBridgeService(ChatCommandService commandService,
                             ChatGrpcClient grpcClient,
                             ChatSseRelay sseRelay,
                             @Qualifier("chatExecutor") ExecutorService chatExecutor) {
        this.commandService = commandService;
        this.grpcClient = grpcClient;
        this.sseRelay = sseRelay;
        this.chatExecutor = chatExecutor;
    }

    public SseEmitter chat(ChatRequest req) {
        SseEmitter emitter = new SseEmitter(160_000L);
        Context.CancellableContext cancellableContext = Context.current().withCancellation();
        emitter.onCompletion(() -> cancellableContext.cancel(null));
        emitter.onTimeout(() -> cancellableContext.cancel(new IllegalStateException("SSE timeout")));
        emitter.onError(cancellableContext::cancel);
        try {
            chatExecutor.execute(() -> runChat(req, emitter, cancellableContext));
        } catch (RejectedExecutionException ex) {
            cancellableContext.cancel(ex);
            // 有界队列满：快速拒绝，不另起无界线程
            sseRelay.completeWithError(emitter, "OVERLOADED", "chat executor saturated");
        }
        return emitter;
    }

    private void runChat(ChatRequest req, SseEmitter emitter, Context.CancellableContext cancellableContext) {
        PreparedChat prepared = null;
        try {
            prepared = commandService.prepare(req);
            final String persistSessionId = prepared.sessionId();
            final String persistTraceId = prepared.traceId();
            // 仅落盘顶层 Agent（agent_name 为空）的中间态事件，避免 Supervisor 模式下 Worker 工具调用污染主历史
            Consumer<AgentEvent> persist = prepared.resume()
                    ? null
                    : event -> {
                        if (event.getAgentName() == null || event.getAgentName().isBlank()) {
                            commandService.persistReactEvent(persistSessionId, event, persistTraceId);
                        }
                    };
            String answer = grpcClient.streamChat(prepared.request(), emitter, cancellableContext, persist);
            if (!cancellableContext.isCancelled()) {
                commandService.saveAssistant(prepared.sessionId(), answer, prepared.traceId());
                sseRelay.sendSession(emitter, prepared.sessionId());
                emitter.complete();
            }
        } catch (ChatCommandException e) {
            sseRelay.completeWithError(emitter, e.getCode(), e.getMessage());
        } catch (Exception e) {
            if (!cancellableContext.isCancelled()) {
                log.error("chat_failed", e);
                sseRelay.completeWithError(emitter, "INTERNAL", e.getMessage());
            }
        } finally {
            cancellableContext.close();
            if (prepared != null) {
                commandService.unlock(prepared.lockKey(), prepared.lockToken());
            }
        }
    }
}
