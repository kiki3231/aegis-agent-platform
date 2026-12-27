package com.agentplatform.admin.service;

import com.agentplatform.admin.controller.AgentController;
import com.agentplatform.admin.dto.CreateAgentRequest;
import com.agentplatform.admin.dto.RegisterToolRequest;
import com.agentplatform.admin.dto.RequestValidation;
import org.junit.jupiter.api.Test;
import com.agentplatform.admin.dto.UpsertMcpServerRequest;
import com.agentplatform.admin.repository.AgentRepository;
import com.agentplatform.admin.repository.AgentVersionRepository;
import com.agentplatform.admin.repository.McpServerRepository;
import com.agentplatform.admin.repository.ToolRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.NullAndEmptySource;
import org.junit.jupiter.params.provider.ValueSource;
import org.springframework.web.server.ResponseStatusException;

import java.util.Map;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;
import static org.mockito.ArgumentMatchers.any;

class RegistrationValidationTest {
    private final ObjectMapper mapper = new ObjectMapper();

    @ParameterizedTest
    @NullAndEmptySource
    @ValueSource(strings = {"   "})
    void agentCreationRequiresAName(String name) {
        AgentRepository agents = mock(AgentRepository.class);
        AgentVersionRepository versions = mock(AgentVersionRepository.class);
        AgentService service = new AgentService(agents, versions, mapper);
        CreateAgentRequest request = new CreateAgentRequest();
        request.setName(name);

        assertBadRequest(() -> service.createAgent(request));
        verifyNoInteractions(agents, versions);
    }

    @ParameterizedTest
    @ValueSource(strings = {"name", "model", "mode"})
    void agentCreationRejectsValuesThatExceedStorage(String field) {
        AgentRepository agents = mock(AgentRepository.class);
        AgentVersionRepository versions = mock(AgentVersionRepository.class);
        AgentService service = new AgentService(agents, versions, mapper);
        CreateAgentRequest request = new CreateAgentRequest();
        request.setName("valid");
        switch (field) {
            case "name" -> request.setName("x".repeat(129));
            case "model" -> request.setModel("x".repeat(129));
            case "mode" -> request.setMode("x".repeat(17));
        }

        assertBadRequest(() -> service.createAgent(request));
        verifyNoInteractions(agents, versions);
    }

    @ParameterizedTest
    @ValueSource(strings = {"name", "endpoint", "idempotencyKey", "authSecretRef", "type"})
    void toolRegistrationRejectsUnstorableOrUnsupportedConfiguration(String field) {
        ToolRepository repository = mock(ToolRepository.class);
        OutboxPublisher outbox = mock(OutboxPublisher.class);
        ToolRegistryService service = new ToolRegistryService(repository, outbox, mapper);
        RegisterToolRequest request = new RegisterToolRequest();
        request.setName("verification");
        request.setType("http");
        request.setEndpoint("https://example.invalid/tool");
        switch (field) {
            case "name" -> request.setName("x".repeat(129));
            case "endpoint" -> request.setEndpoint("https://example.invalid/" + "x".repeat(512));
            case "idempotencyKey" -> request.setIdempotencyKey("x".repeat(257));
            case "authSecretRef" -> request.setAuthSecretRef("env:" + "A".repeat(253));
            case "type" -> request.setType("unsupported");
        }

        assertBadRequest(() -> service.register(request));
        verifyNoInteractions(repository, outbox);
    }

    @ParameterizedTest
    @NullAndEmptySource
    @ValueSource(strings = {"   "})
    void httpToolRequiresAnEndpoint(String endpoint) {
        ToolRepository repository = mock(ToolRepository.class);
        OutboxPublisher outbox = mock(OutboxPublisher.class);
        ToolRegistryService service = new ToolRegistryService(repository, outbox, mapper);
        RegisterToolRequest request = new RegisterToolRequest();
        request.setName("verification");
        request.setEndpoint(endpoint);

        assertBadRequest(() -> service.register(request));
        verifyNoInteractions(repository, outbox);
    }

    @ParameterizedTest
    @ValueSource(strings = {"name", "endpoint"})
    void mcpRegistrationRejectsValuesThatExceedStorage(String field) {
        McpServerRepository repository = mock(McpServerRepository.class);
        OutboxPublisher outbox = mock(OutboxPublisher.class);
        McpServerService service = new McpServerService(repository, outbox, mapper);
        UpsertMcpServerRequest request = new UpsertMcpServerRequest();
        request.setName("verification");
        request.setTransport("streamable_http");
        request.setEndpoint("https://example.invalid/mcp");
        if (field.equals("name")) request.setName("x".repeat(129));
        else request.setEndpoint("x".repeat(513));

        assertBadRequest(() -> service.upsert(request));
        verifyNoInteractions(repository, outbox);
    }

    @ParameterizedTest
    @ValueSource(strings = {"missing", "zero", "negative"})
    void publishRequiresAPositiveVersion(String value) {
        AgentService service = mock(AgentService.class);
        AgentController controller = new AgentController(service);
        Map<String, Integer> body = switch (value) {
            case "zero" -> Map.of("version", 0);
            case "negative" -> Map.of("version", -1);
            default -> Map.of();
        };

        assertBadRequest(() -> controller.publish(1L, body));
        verifyNoInteractions(service);
    }

    @Test
    void storageLengthCountsUnicodeCharacters() {
        assertDoesNotThrow(() -> RequestValidation.requireText("😀".repeat(128), "name", 128));
        assertBadRequest(() -> RequestValidation.requireText("😀".repeat(129), "name", 128));
    }

    @ParameterizedTest
    @ValueSource(strings = {"builtin", "mcp"})
    void nonHttpToolsKeepTheirOptionalEndpoint(String type) {
        ToolRepository repository = mock(ToolRepository.class);
        OutboxPublisher outbox = mock(OutboxPublisher.class);
        RegisterToolRequest request = new RegisterToolRequest();
        request.setName("existing-handler");
        request.setType(type);

        assertEquals(type, new ToolRegistryService(repository, outbox, mapper).register(request).getType());
        verify(repository).save(any());
    }

    private static void assertBadRequest(Runnable action) {
        assertEquals(400, assertThrows(ResponseStatusException.class, action::run).getStatusCode().value());
    }
}
