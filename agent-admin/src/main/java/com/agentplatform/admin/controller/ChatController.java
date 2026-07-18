package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.service.ChatBridgeService;
import org.springframework.http.MediaType;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

@RestController
@RequestMapping("/api/v1")
public class ChatController {

    private final ChatBridgeService chatBridgeService;

    public ChatController(ChatBridgeService chatBridgeService) {
        this.chatBridgeService = chatBridgeService;
    }

    /**
     * Chat SSE。支持标准 {@code Last-Event-ID} 续传（优先于 body.resumeFromSeq）。
     */
    @PostMapping(value = "/chat", produces = MediaType.TEXT_EVENT_STREAM_VALUE)
    public SseEmitter chat(
            @RequestBody ChatRequest req,
            @RequestHeader(value = "Last-Event-ID", required = false) String lastEventId) {
        applyLastEventId(req, lastEventId);
        return chatBridgeService.chat(req);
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
