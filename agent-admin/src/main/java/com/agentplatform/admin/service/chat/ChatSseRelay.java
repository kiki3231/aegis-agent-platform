package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.grpc.AgentEvent;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.MediaType;
import org.springframework.stereotype.Component;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.Map;

/**
 * SSE 事件转发与错误收尾。
 */
@Component
public class ChatSseRelay {

    private static final Logger log = LoggerFactory.getLogger(ChatSseRelay.class);
    private final ObjectMapper mapper = new ObjectMapper();

    public void sendEvent(SseEmitter emitter, AgentEvent event) {
        try {
            SseEmitter.SseEventBuilder sse = SseEmitter.event()
                    .name(eventTypeName(event.getType()))
                    .data(event.getData(), MediaType.APPLICATION_JSON);
            if (event.getEventSeq() > 0) {
                sse.id(Long.toString(event.getEventSeq()));
            }
            emitter.send(sse);
        } catch (Exception e) {
            log.warn("sse_send_failed", e);
        }
    }

    public void sendSession(SseEmitter emitter, String sessionId) throws Exception {
        emitter.send(SseEmitter.event().name("session").data(
                mapper.writeValueAsString(Map.of("session_id", sessionId))));
    }

    public void completeWithError(SseEmitter emitter, String code, String msg) {
        try {
            emitter.send(SseEmitter.event().name("error").data(
                    mapper.writeValueAsString(Map.of(
                            "code", code != null ? code : "INTERNAL",
                            "message", msg != null ? msg : ""))));
        } catch (Exception ignored) {
        }
        emitter.completeWithError(new RuntimeException(msg));
    }

    public String extractFinalAnswer(AgentEvent event) {
        if (event.getType() != AgentEvent.EventType.DONE) {
            return null;
        }
        try {
            Map<?, ?> payload = mapper.readValue(event.getData(), Map.class);
            Object ans = payload.get("final_answer");
            return ans != null ? ans.toString() : null;
        } catch (Exception e) {
            return null;
        }
    }

    private String eventTypeName(AgentEvent.EventType type) {
        return switch (type) {
            case THOUGHT -> "thought";
            case TOOL_CALL -> "tool_call";
            case TOOL_RESULT -> "tool_result";
            case CONFIRM_REQUEST -> "confirm_request";
            case TOKEN -> "token";
            case DONE -> "done";
            case ERROR -> "error";
            default -> "unknown";
        };
    }
}
