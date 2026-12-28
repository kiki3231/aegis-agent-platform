package com.agentplatform.admin.controller;

import com.agentplatform.admin.dto.ConfirmToolRequest;
import com.agentplatform.admin.service.ChatBridgeService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.AfterEach;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.repository.SessionRepository;
import org.springframework.security.authentication.UsernamePasswordAuthenticationToken;
import org.springframework.security.core.context.SecurityContextHolder;
import java.util.List;
import java.util.Optional;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.when;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.InjectMocks;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.Mockito.verify;

@ExtendWith(MockitoExtension.class)
class ChatHitlControllerTest {

    @Mock
    ChatBridgeService chatBridgeService;
    @Mock
    ChatGrpcClient grpcClient;
    @Mock SessionRepository sessions;
    @InjectMocks
    ChatController controller;

    @BeforeEach
    void ownerIdentity() {
        SessionEntity session = new SessionEntity();
        session.setUserId("owner");
        when(sessions.findById(anyString())).thenReturn(Optional.of(session));
        SecurityContextHolder.getContext().setAuthentication(
                new UsernamePasswordAuthenticationToken("owner", null, List.of()));
    }

    @AfterEach
    void clearIdentity() { SecurityContextHolder.clearContext(); }

    @Test
    void confirmDelegatesToUnaryGrpc() {
        ConfirmToolRequest req = new ConfirmToolRequest();
        req.setSessionId("sess-1");
        req.setCallId("call-9");
        req.setApproved(true);
        req.setReason("");

        Map<String, Object> out = controller.confirm(req);
        assertTrue(Boolean.TRUE.equals(out.get("ok")));
        verify(grpcClient).confirmToolCall("sess-1", "call-9", true, "");
    }

    @Test
    void cancelDelegatesToUnaryGrpc() {
        Map<String, Object> out = controller.cancel("sess-2");
        assertEquals("sess-2", out.get("session_id"));
        verify(grpcClient).cancelSession("sess-2");
    }
}
