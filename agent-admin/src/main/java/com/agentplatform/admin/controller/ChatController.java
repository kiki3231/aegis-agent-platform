package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.service.ChatBridgeService;
import org.springframework.http.MediaType;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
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

    @PostMapping(value = "/chat", produces = MediaType.TEXT_EVENT_STREAM_VALUE)
    public SseEmitter chat(@RequestBody ChatRequest req) {
        return chatBridgeService.chat(req);
    }
}
