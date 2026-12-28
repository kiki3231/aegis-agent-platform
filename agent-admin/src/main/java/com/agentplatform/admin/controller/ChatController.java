package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.dto.ConfirmToolRequest;
import com.agentplatform.admin.service.ChatBridgeService;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.security.SessionAccess;
import org.springframework.http.HttpStatus;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.web.server.ResponseStatusException;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import org.springframework.http.MediaType;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.Map;

@RestController
@RequestMapping("/api/v1")
public class ChatController {

    private final ChatBridgeService chatBridgeService;
    private final ChatGrpcClient grpcClient;
    private final SessionRepository sessions;

    public ChatController(ChatBridgeService chatBridgeService, ChatGrpcClient grpcClient, SessionRepository sessions) {
        this.chatBridgeService = chatBridgeService;
        this.grpcClient = grpcClient;
        this.sessions = sessions;
    }

    /**
     * Chat SSE。支持标准 {@code Last-Event-ID} 续传（当 body.resumeFromSeq 未指定时生效）。
     */
    @PostMapping(value = "/chat", produces = MediaType.TEXT_EVENT_STREAM_VALUE)
    public SseEmitter chat(
            @RequestBody ChatRequest req,
            @RequestHeader(value = "Last-Event-ID", required = false) String lastEventId) {
        applyLastEventId(req, lastEventId);
        return chatBridgeService.chat(req);
    }

    /** 危险工具 HITL：将用户决定转 unary gRPC ConfirmToolCall。 */
    @PostMapping("/chat/confirm")
    public Map<String, Object> confirm(@RequestBody ConfirmToolRequest req) {
        requireSessionAccess(req.getSessionId());
        grpcClient.confirmToolCall(
                req.getSessionId(),
                req.getCallId(),
                req.isApproved(),
                req.getReason());
        return Map.of("ok", true);
    }

    /** 用户主动终止：unary gRPC CancelSession。 */
    @PostMapping("/sessions/{id}/cancel")
    public Map<String, Object> cancel(@PathVariable("id") String sessionId) {
        requireSessionAccess(sessionId);
        grpcClient.cancelSession(sessionId);
        return Map.of("ok", true, "session_id", sessionId);
    }

    private void requireSessionAccess(String sessionId) {
        if (sessionId == null || sessionId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "sessionId 必填");
        }
        var session = sessions.findById(sessionId.trim())
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "会话不存在"));
        var authentication = SecurityContextHolder.getContext().getAuthentication();
        if (!SessionAccess.mayAccess(session, SessionAccess.userId(authentication), SessionAccess.isAdmin(authentication))) {
            throw new ResponseStatusException(HttpStatus.FORBIDDEN, "无权访问该会话");
        }
    }

    static void applyLastEventId(ChatRequest req, String lastEventId) {
        if (nilOrBlank(lastEventId)) {
            return;
        }
        try {
            long seq = Long.parseLong(lastEventId.trim());
            if (seq > 0 && (req.getResumeFromSeq() == null || req.getResumeFromSeq() <= 0)) {
                req.setResumeFromSeq(seq);
            }
        } catch (NumberFormatException ignored) {
            // 非法 Last-Event-ID 忽略，回退 body 字段
        }
    }

    private static boolean nilOrBlank(String s) {
        return s == null || s.isBlank();
    }
}
