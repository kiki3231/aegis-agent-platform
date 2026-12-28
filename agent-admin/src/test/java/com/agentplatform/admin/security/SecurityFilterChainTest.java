package com.agentplatform.admin.security;

import com.agentplatform.admin.controller.AgentController;
import com.agentplatform.admin.controller.ChatController;
import com.agentplatform.admin.controller.KnowledgeBaseController;
import com.agentplatform.admin.controller.McpServerController;
import com.agentplatform.admin.controller.ToolController;
import com.agentplatform.admin.service.AgentService;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.repository.SessionRepository;
import org.junit.jupiter.api.BeforeEach;
import java.util.Optional;
import com.agentplatform.admin.service.ChatBridgeService;
import com.agentplatform.admin.service.McpServerService;
import com.agentplatform.admin.service.ToolRegistryService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.kb.KnowledgeIngestService;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.webmvc.test.autoconfigure.WebMvcTest;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.context.annotation.Import;
import org.springframework.http.MediaType;
import org.springframework.security.core.authority.SimpleGrantedAuthority;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.request.MockHttpServletRequestBuilder;

import java.util.List;

import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.*;
import static org.springframework.security.test.web.servlet.request.SecurityMockMvcRequestPostProcessors.user;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.*;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.*;

@WebMvcTest({AgentController.class, ToolController.class, McpServerController.class,
        KnowledgeBaseController.class, ChatController.class})
@Import({SecurityConfig.class, JwtAuthenticationFilter.class})
class SecurityFilterChainTest {
    @Autowired MockMvc mvc;
    @MockitoBean JwtService jwtService;
    @MockitoBean AgentService agents;
    @MockitoBean ToolRegistryService tools;
    @MockitoBean McpServerService mcp;
    @MockitoBean KnowledgeIngestService knowledge;
    @MockitoBean ChatBridgeService chat;
    @MockitoBean ChatGrpcClient grpc;
    @MockitoBean SessionRepository sessions;

    @BeforeEach
    void ownedSession() {
        SessionEntity session = new SessionEntity();
        session.setId("s");
        session.setUserId("developer");
        when(sessions.findById("s")).thenReturn(Optional.of(session));
    }

    @Test
    void unauthenticatedApiRequestReturns401() throws Exception {
        mvc.perform(get("/api/v1/agents"))
                .andExpect(status().isUnauthorized());
        verifyNoInteractions(agents);
    }

    @Test
    void invalidBearerTokenReturns401() throws Exception {
        when(jwtService.parse("invalid")).thenThrow(new IllegalArgumentException("invalid token"));
        mvc.perform(get("/api/v1/agents").header("Authorization", "Bearer invalid"))
                .andExpect(status().isUnauthorized())
                .andExpect(jsonPath("$.error").value("invalid_token"));
        verifyNoInteractions(agents);
    }

    @Test
    void validBearerAuthoritiesReachTheRealFilterChain() throws Exception {
        when(jwtService.parse("viewer")).thenReturn(new JwtService.JwtPrincipal("viewer",
                List.of(new SimpleGrantedAuthority("ROLE_VIEWER"))));
        mvc.perform(get("/api/v1/agents").header("Authorization", "Bearer viewer"))
                .andExpect(status().isOk());
        verify(agents).listAgents();
    }

    @ParameterizedTest
    @ValueSource(strings = {"/api/v1/agents", "/api/v1/agents/1/versions", "/api/v1/tools",
            "/api/v1/mcp-servers", "/api/v1/knowledge-bases", "/api/v1/knowledge-bases/1/documents"})
    void viewerCanReadCatalogs(String path) throws Exception {
        mvc.perform(get(path).with(user("viewer").roles("VIEWER")))
                .andExpect(status().isOk());
    }

    @ParameterizedTest
    @ValueSource(strings = {"POST /api/v1/agents", "PUT /api/v1/agents/1", "POST /api/v1/tools",
            "POST /api/v1/mcp-servers", "DELETE /api/v1/mcp-servers/test",
            "POST /api/v1/knowledge-bases", "POST /api/v1/knowledge-bases/1/documents",
            "POST /api/v1/chat", "POST /api/v1/chat/confirm", "POST /api/v1/sessions/s/cancel",
            "POST /api/v1/agents/1/publish"})
    void viewerCannotMutateOrRunAgents(String operation) throws Exception {
        mvc.perform(operation(operation).with(user("viewer").roles("VIEWER")))
                .andExpect(status().isForbidden());
        verifyNoInteractions(agents, tools, mcp, knowledge, chat, grpc);
    }

    @ParameterizedTest
    @ValueSource(strings = {"POST /api/v1/agents", "PUT /api/v1/agents/1", "POST /api/v1/tools",
            "POST /api/v1/mcp-servers", "DELETE /api/v1/mcp-servers/test",
            "POST /api/v1/knowledge-bases", "POST /api/v1/knowledge-bases/1/documents",
            "POST /api/v1/chat/confirm", "POST /api/v1/sessions/s/cancel"})
    void developerCanEditAndControlRuns(String operation) throws Exception {
        mvc.perform(operation(operation).with(user("developer").roles("DEVELOPER")))
                .andExpect(status().isOk());
    }

    @Test
    void developerCannotPublish() throws Exception {
        mvc.perform(post("/api/v1/agents/1/publish").with(user("developer").roles("DEVELOPER"))
                        .contentType(MediaType.APPLICATION_JSON).content("{\"version\":1}"))
                .andExpect(status().isForbidden());
        verifyNoInteractions(agents);
    }

    @Test
    void adminCanPublish() throws Exception {
        mvc.perform(post("/api/v1/agents/1/publish").with(user("admin").roles("ADMIN"))
                        .contentType(MediaType.APPLICATION_JSON).content("{\"version\":1}"))
                .andExpect(status().isOk());
        verify(agents).publish(1L, 1);
    }

    @Test
    void authenticatedUnknownRoleStillReceives403() throws Exception {
        mvc.perform(get("/api/v1/agents").with(user("other").roles("OTHER")))
                .andExpect(status().isForbidden());
        verifyNoInteractions(agents);
    }

    private static MockHttpServletRequestBuilder operation(String operation) {
        String[] parts = operation.split(" ", 2);
        MockHttpServletRequestBuilder request = switch (parts[0]) {
            case "PUT" -> put(parts[1]);
            case "DELETE" -> delete(parts[1]);
            default -> post(parts[1]);
        };
        return request.contentType(MediaType.APPLICATION_JSON).content(parts[1].equals("/api/v1/chat/confirm")
                ? "{\"sessionId\":\"s\",\"callId\":\"c\"}" : "{}");
    }
}
