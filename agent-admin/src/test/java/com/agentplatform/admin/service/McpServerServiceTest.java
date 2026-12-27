package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.UpsertMcpServerRequest;
import com.agentplatform.admin.entity.McpServerEntity;
import com.agentplatform.admin.repository.McpServerRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Test;
import org.springframework.security.authentication.UsernamePasswordAuthenticationToken;
import org.springframework.security.core.authority.SimpleGrantedAuthority;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.web.server.ResponseStatusException;

import java.util.List;
import java.util.Map;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

class McpServerServiceTest {
    private final McpServerRepository repository = mock(McpServerRepository.class);
    private final OutboxPublisher outbox = mock(OutboxPublisher.class);
    private final ObjectMapper mapper = new ObjectMapper();
    private final McpServerService service = new McpServerService(repository, outbox, mapper);

    @AfterEach
    void clearIdentity() { SecurityContextHolder.clearContext(); }

    @Test
    void normalizedNameUpdatesTheExistingServer() {
        McpServerEntity existing = new McpServerEntity();
        existing.setId(7L);
        existing.setName("catalog");
        when(repository.findByName("catalog")).thenReturn(Optional.of(existing));
        UpsertMcpServerRequest request = request();
        request.setName(" catalog ");

        McpServerEntity result = service.upsert(request);

        assertSame(existing, result);
        assertEquals("catalog", result.getName());
        verify(repository).findByName("catalog");
    }

    @Test
    void nestedSecretReferenceCannotBypassTheExistingValidation() {
        UpsertMcpServerRequest request = request();
        request.setAuthConfig(Map.of("auth_secret_ref", "sk-plaintext-secret"));

        ResponseStatusException error = assertThrows(ResponseStatusException.class, () -> service.upsert(request));

        assertEquals(400, error.getStatusCode().value());
        verifyNoInteractions(repository, outbox);
    }

    @Test
    void nestedValidSecretReferenceRemainsCompatible() throws Exception {
        UpsertMcpServerRequest request = request();
        request.setAuthConfig(Map.of("auth_secret_ref", "env:MCP_TOKEN", "custom", true));

        McpServerEntity result = service.upsert(request);

        assertEquals("env:MCP_TOKEN", mapper.readTree(result.getAuthConfig()).get("auth_secret_ref").asText());
        assertTrue(mapper.readTree(result.getAuthConfig()).get("custom").asBoolean());
    }

    @Test
    void topLevelSecretReferenceOverridesTheLegacyConfig() throws Exception {
        UpsertMcpServerRequest request = request();
        request.setAuthSecretRef("env:NEW_TOKEN");
        request.setAuthConfig(Map.of("auth_secret_ref", "old-invalid-value"));

        McpServerEntity result = service.upsert(request);

        assertEquals("env:NEW_TOKEN", mapper.readTree(result.getAuthConfig()).get("auth_secret_ref").asText());
    }

    @Test
    void developerCannotRegisterStdio() {
        identity("DEVELOPER");
        UpsertMcpServerRequest request = request();
        request.setTransport("stdio");

        ResponseStatusException error = assertThrows(ResponseStatusException.class, () -> service.upsert(request));

        assertEquals(403, error.getStatusCode().value());
        verifyNoInteractions(repository, outbox);
    }

    @Test
    void adminCanRegisterStdio() {
        identity("ADMIN");
        UpsertMcpServerRequest request = request();
        request.setTransport("stdio");
        request.setEndpoint("verification-command");

        assertEquals("stdio", service.upsert(request).getTransport());
        verify(repository).save(any());
        verify(outbox).enqueue(anyString(), anyString(), anyString(), anyString());
    }

    private static void identity(String role) {
        SecurityContextHolder.getContext().setAuthentication(new UsernamePasswordAuthenticationToken(
                role.toLowerCase(), null, List.of(new SimpleGrantedAuthority("ROLE_" + role))));
    }

    private static UpsertMcpServerRequest request() {
        UpsertMcpServerRequest request = new UpsertMcpServerRequest();
        request.setName("catalog");
        request.setTransport("streamable_http");
        request.setEndpoint("https://example.invalid/mcp");
        return request;
    }
}
