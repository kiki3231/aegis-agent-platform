package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.grpc.AgentEvent;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;

/**
 * SSE ↔ gRPC 事件契约：event_seq 映射为 Last-Event-ID，DONE 可提取 final_answer。
 */
class ChatSseRelayTest {

    private final ChatSseRelay relay = new ChatSseRelay(new ObjectMapper());

    @Test
    void sseIdMirrorsPositiveEventSeq() {
        assertEquals("7", ChatSseRelay.sseIdForEventSeq(7));
        assertNull(ChatSseRelay.sseIdForEventSeq(0));
        assertNull(ChatSseRelay.sseIdForEventSeq(-1));
    }

    @Test
    void extractFinalAnswerFromDone() {
        AgentEvent done = AgentEvent.newBuilder()
                .setType(AgentEvent.EventType.DONE)
                .setEventSeq(3)
                .setData("{\"final_answer\":\"hello\",\"iterations\":1}")
                .build();
        assertEquals("hello", relay.extractFinalAnswer(done));
        assertEquals("3", ChatSseRelay.sseIdForEventSeq(done.getEventSeq()));
    }

    @Test
    void extractFinalAnswerIgnoresNonDone() {
        AgentEvent token = AgentEvent.newBuilder()
                .setType(AgentEvent.EventType.TOKEN)
                .setEventSeq(1)
                .setData("{\"content\":\"x\"}")
                .build();
        assertNull(relay.extractFinalAnswer(token));
    }

    @Test
    void extractFinalAnswerIgnoresWorkerDone() {
        AgentEvent worker = AgentEvent.newBuilder().setType(AgentEvent.EventType.DONE)
                .setAgentName("worker-a").setData("{\"final_answer\":\"worker answer\"}").build();
        assertNull(relay.extractFinalAnswer(worker));
    }

    @Test
    void extractFinalAnswerToleratesMalformedJson() {
        AgentEvent done = AgentEvent.newBuilder()
                .setType(AgentEvent.EventType.DONE)
                .setData("not-json")
                .build();
        assertNull(relay.extractFinalAnswer(done));
    }
}
