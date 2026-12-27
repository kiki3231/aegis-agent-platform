package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.ValueOperations;
import org.springframework.security.authentication.UsernamePasswordAuthenticationToken;
import org.springframework.security.core.authority.SimpleGrantedAuthority;
import org.springframework.security.core.context.SecurityContextHolder;

import java.time.Duration;
import java.util.ArrayDeque;
import java.util.List;
import java.util.Optional;
import java.util.concurrent.AbstractExecutorService;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

class ChatSessionAuthorizationTest {
    @AfterEach void clearIdentity() { SecurityContextHolder.clearContext(); }

    @ParameterizedTest
    @CsvSource({"alice,DEVELOPER,1,allowed", "operator,ADMIN,1,allowed", "bob,DEVELOPER,1,FORBIDDEN",
            "alice,DEVELOPER,2,REQUEST_CONFLICT", "operator,ADMIN,2,REQUEST_CONFLICT"})
    @SuppressWarnings("unchecked")
    void existingSessionRequiresItsOwnerAndItsOriginalAgent(String user, String role, long agentId, String outcome) {
        SessionRepository sessions = mock(SessionRepository.class);
        SessionEntity session = new SessionEntity();
        session.setId("owned-session");
        session.setAgentId(1L);
        session.setAgentVersion(1);
        session.setUserId("alice");
        when(sessions.findById("owned-session")).thenReturn(Optional.of(session));
        StringRedisTemplate redis = mock(StringRedisTemplate.class);
        ValueOperations<String, String> values = mock(ValueOperations.class);
        when(redis.opsForValue()).thenReturn(values);
        when(values.setIfAbsent(anyString(), anyString(), any(Duration.class))).thenReturn(true);
        AgentService agents = mock(AgentService.class);
        AgentVersionEntity version = new AgentVersionEntity();
        version.setVersion(1);
        when(agents.getPublishedVersion(anyLong())).thenReturn(version);
        MessageRepository messages = mock(MessageRepository.class);
        when(messages.findBySessionIdOrderByIdAsc(anyString())).thenReturn(List.of());
        when(messages.reserveUserRequest(anyString(), anyString(), anyString(), anyString())).thenAnswer(inv -> {
            var question = new MessageEntity(); question.setSessionId(inv.getArgument(0)); question.setRole("user");
            question.setContent(inv.getArgument(1)); question.setTraceId(inv.getArgument(2)); question.setRequestKey(inv.getArgument(3));
            return Optional.of(question);
        });
        ChatCommandService commands = new ChatCommandService(sessions, messages, agents, redis,
                new ObjectMapper(), 120, mock(ScheduledExecutorService.class));
        ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        ChatSseRelay relay = mock(ChatSseRelay.class);
        ManualExecutor executor = new ManualExecutor();
        ChatBridgeService bridge = new ChatBridgeService(commands, grpc, relay, executor, 1);
        ChatRequest request = new ChatRequest();
        request.setAgentId(agentId);
        request.setSessionId("owned-session");
        request.setMessage("private follow-up");
        request.setUserId("alice");
        SecurityContextHolder.getContext().setAuthentication(new UsernamePasswordAuthenticationToken(user,
                null, List.of(new SimpleGrantedAuthority("ROLE_" + role))));

        bridge.chat(request);
        SecurityContextHolder.clearContext();
        executor.runAll();

        if ("allowed".equals(outcome)) {
            verify(grpc).streamChatAsync(any(), eq(user), any(), any(), any(), any(), any());
        } else {
            verifyNoInteractions(grpc);
            verify(relay).completeWithError(any(), eq(outcome), anyString());
            verify(messages, never()).save(any());
            verify(messages, never()).reserveUserRequest(anyString(), anyString(), anyString(), anyString());
            verify(messages, never()).findRunRequestIdentity(anyString());
            verify(messages, never()).runIdExists(anyString());
            verify(messages, never()).findBySessionIdOrderByIdAsc(anyString());
            assertEquals(1, bridge.availableInFlightPermits());
        }
    }

    private static class ManualExecutor extends AbstractExecutorService {
        private final ArrayDeque<Runnable> tasks = new ArrayDeque<>();
        void runAll() { while (!tasks.isEmpty()) tasks.removeFirst().run(); }
        @Override public void execute(Runnable task) { tasks.addLast(task); }
        @Override public void shutdown() {}
        @Override public List<Runnable> shutdownNow() { return List.of(); }
        @Override public boolean isShutdown() { return false; }
        @Override public boolean isTerminated() { return false; }
        @Override public boolean awaitTermination(long timeout, TimeUnit unit) { return true; }
    }
}
