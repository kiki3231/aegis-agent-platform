package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatCommandService.ChatCommandException;
import com.agentplatform.admin.service.chat.ChatCommandService.PreparedChat;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Service;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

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

    public ChatBridgeService(ChatCommandService commandService,
                             ChatGrpcClient grpcClient,
                             ChatSseRelay sseRelay) {
        this.commandService = commandService;
        this.grpcClient = grpcClient;
        this.sseRelay = sseRelay;
    }

    public SseEmitter chat(ChatRequest req) {
        SseEmitter emitter = new SseEmitter(120_000L);
        new Thread(() -> runChat(req, emitter)).start();
        return emitter;
    }

    private void runChat(ChatRequest req, SseEmitter emitter) {
        PreparedChat prepared = null;
        try {
            prepared = commandService.prepare(req);
            String answer = grpcClient.streamChat(prepared.request(), emitter, null);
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
