package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.ChatRequest;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNull;

class ChatControllerTest {

    @Test
    void applyLastEventIdWhenBodyMissing() {
        ChatRequest req = new ChatRequest();
        ChatController.applyLastEventId(req, "42");
        assertEquals(42L, req.getResumeFromSeq());
    }

    @Test
    void bodyResumeFromSeqTakesPrecedence() {
        ChatRequest req = new ChatRequest();
        req.setResumeFromSeq(10L);
        ChatController.applyLastEventId(req, "42");
        assertEquals(10L, req.getResumeFromSeq());
    }

    @Test
    void ignoreInvalidLastEventId() {
        ChatRequest req = new ChatRequest();
        ChatController.applyLastEventId(req, "not-a-number");
        assertNull(req.getResumeFromSeq());
    }
}
