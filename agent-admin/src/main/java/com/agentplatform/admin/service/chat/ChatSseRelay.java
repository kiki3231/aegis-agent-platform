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
    private final ObjectMapper mapper;

    public ChatSseRelay(ObjectMapper mapper) {
        this.mapper = mapper;
    }

    /**
     * 向 SSE 客户端发送事件。返回 false 表示连接已断开或写入失败，调用方应取消上游 gRPC 流。
     */
    public boolean sendEvent(SseEmitter emitter, AgentEvent event) {
        try {
            SseEmitter.SseEventBuilder sse = SseEmitter.event()
                    .name(eventTypeName(event.getType()))
                    .data(event.getData(), MediaType.APPLICATION_JSON);
            String sseId = sseIdForEventSeq(event.getEventSeq());
            if (sseId != null) {
                sse.id(sseId);
            }
            emitter.send(sse);
            return true;
        } catch (Exception e) {
            log.warn("sse_send_failed type={} err={}", event.getType(), e.getMessage());
            return false;
        }
    }

    /**
     * SSE id 与 gRPC event_seq 对齐，供 Last-Event-ID / resume_from_seq 续传。
     * event_seq &lt;= 0 时不写 id（避免客户端误续传）。
     */
    static String sseIdForEventSeq(long eventSeq) {
        return eventSeq > 0 ? Long.toString(eventSeq) : null;
    }

    public void sendSession(SseEmitter emitter, String sessionId) throws Exception {
        emitter.send(SseEmitter.event().name("session").data(
                mapper.writeValueAsString(Map.of("session_id", sessionId))));
    }

    public void sendStreamComplete(SseEmitter emitter) throws Exception {
        emitter.send(SseEmitter.event().name("stream_complete").data("{}"));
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
        if (event.getType() != AgentEvent.EventType.DONE || !event.getAgentName().isEmpty()) {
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
