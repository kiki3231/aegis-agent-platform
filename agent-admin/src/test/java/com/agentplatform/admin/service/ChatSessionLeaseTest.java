package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.ValueOperations;

import java.time.Duration;
import java.util.List;
import java.util.concurrent.AbstractExecutorService;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;

import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.*;

class ChatSessionLeaseTest {

    @Test
    @SuppressWarnings("unchecked")
    void aLongStreamKeepsItsSessionLocked() throws Exception {
        StringRedisTemplate redis = mock(StringRedisTemplate.class);
        ValueOperations<String, String> values = mock(ValueOperations.class);
        when(redis.opsForValue()).thenReturn(values);
        AtomicLong expiry = new AtomicLong();
        when(values.setIfAbsent(anyString(), anyString(), any(Duration.class))).thenAnswer(inv -> {
            long now = System.nanoTime();
            if (expiry.get() > now) return false;
            Duration ttl = inv.getArgument(2);
            expiry.set(now + ttl.toNanos());
            return true;
        });
        AgentService agents = mock(AgentService.class);
        AgentVersionEntity version = new AgentVersionEntity();
        version.setVersion(1);
        when(agents.getPublishedVersion(1L)).thenReturn(version);
        MessageRepository messages = mock(MessageRepository.class);
        when(messages.findBySessionIdOrderByIdAsc(anyString())).thenReturn(List.of());
        ChatCommandService commands = new ChatCommandService(mock(SessionRepository.class), messages,
                agents, redis, new ObjectMapper(), 1);
        ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        ChatSseRelay relay = mock(ChatSseRelay.class);
        ChatBridgeService bridge = new ChatBridgeService(commands, grpc, relay, new DirectExecutor(), 2);

        bridge.chat(request());
        Thread.sleep(1200);
        bridge.chat(request());

        verify(grpc, times(1)).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        verify(relay).completeWithError(any(), eq("SESSION_BUSY"), anyString());
    }

    private static ChatRequest request() {
        ChatRequest request = new ChatRequest();
        request.setSessionId("one-session");
        request.setAgentId(1L);
        request.setMessage("hello");
        return request;
    }

    private static class DirectExecutor extends AbstractExecutorService {
        @Override public void execute(Runnable command) { command.run(); }
        @Override public void shutdown() {}
        @Override public List<Runnable> shutdownNow() { return List.of(); }
        @Override public boolean isShutdown() { return false; }
        @Override public boolean isTerminated() { return false; }
        @Override public boolean awaitTermination(long timeout, TimeUnit unit) { return true; }
    }
}
