package com.agentplatform.admin.security;

import com.agentplatform.admin.controller.ChatController;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.ChatBridgeService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.webmvc.test.autoconfigure.WebMvcTest;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.context.annotation.Import;
import org.springframework.http.MediaType;
import org.springframework.security.core.authority.SimpleGrantedAuthority;
import org.springframework.test.web.servlet.MockMvc;

import java.util.List;
import java.util.Optional;

import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

@WebMvcTest(ChatController.class)
@Import({SecurityConfig.class, JwtAuthenticationFilter.class})
class SessionControlAuthorizationTest {
    @Autowired MockMvc mvc;
    @MockitoBean JwtService jwtService;
    @MockitoBean SessionRepository sessions;
    @MockitoBean ChatBridgeService bridge;
    @MockitoBean ChatGrpcClient grpc;

    @BeforeEach
    void identitiesAndSession() {
        SessionEntity session = new SessionEntity();
        session.setId("owned-session");
        session.setUserId("alice");
        session.setAgentId(1L);
        when(sessions.findById("owned-session")).thenReturn(Optional.of(session));
        when(jwtService.parse("alice-token")).thenReturn(principal("alice", "DEVELOPER"));
        when(jwtService.parse("bob-token")).thenReturn(principal("bob", "DEVELOPER"));
        when(jwtService.parse("admin-token")).thenReturn(principal("operator", "ADMIN"));
    }

    @ParameterizedTest
    @CsvSource({"alice-token,owned-session,200", "admin-token,owned-session,200",
            "bob-token,owned-session,403", "alice-token,missing-session,404"})
    void cancelChecksTheStoredOwnerBeforeCallingGrpc(String token, String sessionId, int expected) throws Exception {
        mvc.perform(post("/api/v1/sessions/" + sessionId + "/cancel")
                        .header("Authorization", "Bearer " + token))
                .andExpect(status().is(expected));
        if (expected == 200) verify(grpc).cancelSession(sessionId);
        else verifyNoInteractions(grpc);
    }

    @ParameterizedTest
    @CsvSource({"alice-token,owned-session,200", "admin-token,owned-session,200",
            "bob-token,owned-session,403", "alice-token,missing-session,404"})
    void confirmationChecksTheStoredOwnerBeforeCallingGrpc(String token, String sessionId, int expected) throws Exception {
        mvc.perform(post("/api/v1/chat/confirm").header("Authorization", "Bearer " + token)
                        .contentType(MediaType.APPLICATION_JSON)
                        .content("{\"sessionId\":\"" + sessionId + "\",\"callId\":\"call-1\",\"approved\":true}"))
                .andExpect(status().is(expected));
        if (expected == 200) verify(grpc).confirmToolCall(sessionId, "call-1", true, null);
        else verifyNoInteractions(grpc);
    }

    @Test
    void anonymousControlStillRequiresAuthentication() throws Exception {
        mvc.perform(post("/api/v1/sessions/owned-session/cancel")).andExpect(status().isUnauthorized());
        verifyNoInteractions(grpc, sessions);
    }

    private static JwtService.JwtPrincipal principal(String user, String role) {
        return new JwtService.JwtPrincipal(user, List.of(new SimpleGrantedAuthority("ROLE_" + role)));
    }
}
