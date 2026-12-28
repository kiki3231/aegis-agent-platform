package com.agentplatform.admin.security;

import com.agentplatform.admin.dto.WorkerRefRequest;
import com.fasterxml.jackson.databind.ObjectMapper;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
import java.util.List;
import java.util.concurrent.CompletableFuture;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.autoconfigure.EnableAutoConfiguration;
import org.springframework.boot.jdbc.autoconfigure.DataSourceAutoConfiguration;
import org.springframework.boot.hibernate.autoconfigure.HibernateJpaAutoConfiguration;
import org.springframework.boot.data.redis.autoconfigure.DataRedisAutoConfiguration;
import org.springframework.boot.data.redis.autoconfigure.DataRedisRepositoriesAutoConfiguration;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.test.web.server.LocalServerPort;
import org.springframework.context.annotation.Configuration;
import org.springframework.context.annotation.Import;
import org.springframework.http.HttpStatus;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;
import org.springframework.web.context.request.async.DeferredResult;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;

@SpringBootTest(classes = SecurityHttpErrorTest.Application.class,
        webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT,
        properties = "agent.security.jwt.secret=verification-only-secret-at-least-32-characters")
class SecurityHttpErrorTest {
    @Configuration(proxyBeanMethods = false)
    @EnableAutoConfiguration(exclude = {DataSourceAutoConfiguration.class, HibernateJpaAutoConfiguration.class,
            DataRedisAutoConfiguration.class, DataRedisRepositoriesAutoConfiguration.class})
    @Import({SecurityConfig.class, JwtAuthenticationFilter.class, JwtService.class, ErrorEndpoints.class})
    static class Application {}

    @RestController
    static class ErrorEndpoints {
        @GetMapping("/api/v1/agents")
        String catalog() { return "[]"; }

        @PostMapping("/api/v1/agents")
        String create() { return "created"; }

        @PostMapping("/api/v1/agents/json-contract")
        WorkerRefRequest jsonContract(@RequestBody WorkerRefRequest worker) { return worker; }

        @GetMapping("/api/v1/agents/async")
        DeferredResult<String> async() {
            DeferredResult<String> result = new DeferredResult<>(5000L);
            CompletableFuture.runAsync(() -> result.setResult("async-result"));
            return result;
        }

        @GetMapping("/api/v1/agents/bad-request")
        String badRequest() { throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "invalid request"); }

        @GetMapping("/api/v1/agents/not-found")
        String missing() { throw new ResponseStatusException(HttpStatus.NOT_FOUND, "missing resource"); }

        @GetMapping("/api/v1/agents/failure")
        String failure() { throw new IllegalStateException("verification failure"); }
    }

    @LocalServerPort int port;
    @Autowired JwtService jwt;
    private final HttpClient client = HttpClient.newBuilder().connectTimeout(Duration.ofSeconds(3)).build();

    private HttpResponse<String> request(String method, String path, PlatformRole role) throws Exception {
        HttpRequest.Builder builder = HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + port + path))
                .timeout(Duration.ofSeconds(10)).header("Accept", "application/json")
                .method(method, HttpRequest.BodyPublishers.noBody());
        if (role != null) builder.header("Authorization", "Bearer " + jwt.issueToken("verification", List.of(role)));
        return client.send(builder.build(), HttpResponse.BodyHandlers.ofString());
    }

    @Test
    void realJwtViewerWriteReturns403ThroughServletErrorDispatch() throws Exception {
        assertEquals(200, request("GET", "/api/v1/agents", PlatformRole.VIEWER).statusCode());
        HttpResponse<String> response = request("POST", "/api/v1/agents", PlatformRole.VIEWER);
        assertEquals(403, response.statusCode(), response.body());
    }

    @ParameterizedTest
    @CsvSource({"bad-request,400", "not-found,404", "failure,500", "unknown-resource,404"})
    void applicationErrorKeepsItsOriginalStatus(String path, int status) throws Exception {
        HttpResponse<String> response = request("GET", "/api/v1/agents/" + path, PlatformRole.ADMIN);
        assertEquals(status, response.statusCode(), response.body());
    }

    @Test
    void anonymousRequestsRemainUnauthorizedIncludingDirectErrorPath() throws Exception {
        assertEquals(401, request("GET", "/api/v1/agents", null).statusCode());
        assertEquals(401, request("GET", "/error", null).statusCode());
    }

    @Test
    void authenticatedAsyncResponseKeepsOriginalAuthorization() throws Exception {
        HttpResponse<String> response = request("GET", "/api/v1/agents/async", PlatformRole.VIEWER);
        assertEquals(200, response.statusCode(), response.body());
        assertEquals("async-result", response.body());
        assertEquals(401, request("GET", "/api/v1/agents/async", null).statusCode());
    }

    @Test
    void existingWorkerJsonKeepsSnakeCaseUnicodeAndUnknownFieldCompatibility() throws Exception {
        String body = """
                {"agent_id":"42","agent_version":3,"name":"工具", "ignored":true,
                 "definition":{"system_prompt":"保持原文","max_iterations":9,"tool_ids":[1,2]}}
                """;
        HttpRequest request = HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + port + "/api/v1/agents/json-contract"))
                .timeout(Duration.ofSeconds(10)).header("Content-Type", "application/json")
                .header("Authorization", "Bearer " + jwt.issueToken("verification", List.of(PlatformRole.ADMIN)))
                .POST(HttpRequest.BodyPublishers.ofString(body)).build();
        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
        assertEquals(200, response.statusCode(), response.body());
        var json = new ObjectMapper().readTree(response.body());
        assertEquals("42", json.path("agent_id").asText());
        assertEquals(3, json.path("agent_version").asInt());
        assertEquals("工具", json.path("name").asText());
        assertEquals("保持原文", json.path("definition").path("system_prompt").asText());
        assertEquals(9, json.path("definition").path("max_iterations").asInt());
        assertEquals(2, json.path("definition").path("tool_ids").size());
        assertFalse(json.has("agentId"));
        assertFalse(json.has("ignored"));
    }
}
