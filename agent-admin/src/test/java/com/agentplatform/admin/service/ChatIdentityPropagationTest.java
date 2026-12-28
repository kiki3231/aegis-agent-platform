package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.ValueOperations;
import org.springframework.security.authentication.UsernamePasswordAuthenticationToken;
import org.springframework.security.core.context.SecurityContextHolder;

import java.time.Duration;
import java.util.ArrayDeque;
import java.util.List;
import java.util.Optional;
import java.util.concurrent.AbstractExecutorService;
import java.util.concurrent.TimeUnit;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.*;

class ChatIdentityPropagationTest {

    @Test
    @SuppressWarnings("unchecked")
    void sessionKeepsTheAuthenticatedUserAcrossTheAsyncBoundary() {
        SessionRepository sessions = mock(SessionRepository.class);
        MessageRepository messages = mock(MessageRepository.class);
        AgentService agents = mock(AgentService.class);
        StringRedisTemplate redis = mock(StringRedisTemplate.class);
        ValueOperations<String, String> values = mock(ValueOperations.class);
        when(redis.opsForValue()).thenReturn(values);
        when(values.setIfAbsent(anyString(), anyString(), any(Duration.class))).thenReturn(true);
        when(messages.findBySessionIdOrderByIdAsc(anyString())).thenReturn(List.of());
        when(messages.reserveUserRequest(anyString(), anyString(), anyString(), anyString())).thenAnswer(inv -> {
            var question = new MessageEntity(); question.setSessionId(inv.getArgument(0)); question.setRole("user");
            question.setContent(inv.getArgument(1)); question.setTraceId(inv.getArgument(2)); question.setRequestKey(inv.getArgument(3));
            return Optional.of(question);
        });
        AgentVersionEntity version = new AgentVersionEntity();
        version.setVersion(1);
        when(agents.getPublishedVersion(1L)).thenReturn(version);
        ChatCommandService commands = new ChatCommandService(sessions, messages, agents, redis,
                new ObjectMapper(), 120, mock(java.util.concurrent.ScheduledExecutorService.class));
        ManualExecutor executor = new ManualExecutor();
        ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        ChatBridgeService bridge = new ChatBridgeService(commands, grpc,
                mock(ChatSseRelay.class), executor, 1);
        ChatRequest request = new ChatRequest();
        request.setAgentId(1L);
        request.setMessage("hello");
        request.setUserId("caller-controlled");

        SecurityContextHolder.getContext().setAuthentication(
                new UsernamePasswordAuthenticationToken("authenticated-user", null, List.of()));
        try {
            bridge.chat(request);
        } finally {
            SecurityContextHolder.clearContext();
        }
        executor.runNext();

        ArgumentCaptor<SessionEntity> stored = ArgumentCaptor.forClass(SessionEntity.class);
        verify(sessions).save(stored.capture());
        assertEquals("authenticated-user", stored.getValue().getUserId());
        ArgumentCaptor<String> questionTrace = ArgumentCaptor.forClass(String.class);
        verify(messages).reserveUserRequest(anyString(), eq("hello"), questionTrace.capture(), anyString());
        ArgumentCaptor<AgentRequest> sent = ArgumentCaptor.forClass(AgentRequest.class);
        verify(grpc).streamChatAsync(sent.capture(), any(), any(), any(), any(), any(), any());
        assertNotNull(questionTrace.getValue());
        assertEquals(sent.getValue().getTraceId(), questionTrace.getValue());
    }

    private static class ManualExecutor extends AbstractExecutorService {
        private final ArrayDeque<Runnable> tasks = new ArrayDeque<>();

        void runNext() { tasks.removeFirst().run(); }
        @Override public void execute(Runnable command) { tasks.addLast(command); }
        @Override public void shutdown() {}
        @Override public List<Runnable> shutdownNow() { return List.of(); }
        @Override public boolean isShutdown() { return false; }
        @Override public boolean isTerminated() { return false; }
        @Override public boolean awaitTermination(long timeout, TimeUnit unit) { return true; }
    }
}
