package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatCommandService.ChatCommandException;
import com.agentplatform.admin.service.chat.ChatCommandService.PreparedChat;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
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
 * 具体职责已拆到 {@link ChatCommandService} / {@link ChatGrpcClient} / {@link ChatSseRelay}。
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
        SseEmitter emitter = new SseEmitter(120_000L);
        try {
            chatExecutor.execute(() -> runChat(req, emitter));
        } catch (RejectedExecutionException ex) {
            // 有界队列满：快速拒绝，不另起无界线程
            sseRelay.completeWithError(emitter, "OVERLOADED", "chat executor saturated");
        }
        return emitter;
    }

    private void runChat(ChatRequest req, SseEmitter emitter) {
        PreparedChat prepared = null;
        try {
            prepared = commandService.prepare(req);
            final String persistSessionId = prepared.sessionId();
            final String persistTraceId = prepared.traceId();
            Consumer<AgentEvent> persist = prepared.resume()
                    ? null
                    : event -> commandService.persistReactEvent(persistSessionId, event, persistTraceId);
            String answer = grpcClient.streamChat(prepared.request(), emitter, persist);
            commandService.saveAssistant(prepared.sessionId(), answer, prepared.traceId());
            sseRelay.sendSession(emitter, prepared.sessionId());
            emitter.complete();
        } catch (ChatCommandException e) {
            sseRelay.completeWithError(emitter, e.getCode(), e.getMessage());
        } catch (Exception e) {
            log.error("chat_failed", e);
            sseRelay.completeWithError(emitter, "INTERNAL", e.getMessage());
        } finally {
            if (prepared != null) {
                commandService.unlock(prepared.lockKey());
            }
        }
    }
}
