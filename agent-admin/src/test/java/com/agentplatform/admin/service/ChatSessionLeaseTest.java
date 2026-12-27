package com.agentplatform.admin.service;

import com.agentplatform.admin.config.ChatExecutorConfig;
import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.grpc.Context;
import org.junit.jupiter.api.Test;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.ValueOperations;
import org.springframework.data.redis.core.script.DefaultRedisScript;

import java.time.Duration;
import java.util.List;
import java.util.Optional;
import java.util.concurrent.AbstractExecutorService;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.ScheduledThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

class ChatSessionLeaseTest {

    @Test
    void aLongStreamKeepsItsSessionLocked() {
        Fixture f = new Fixture();
        f.bridge.chat(request());
        f.advanceAndRenew(400);
        f.advanceAndRenew(400);
        f.now.addAndGet(400);

        f.bridge.chat(request());

        verify(f.grpc, times(1)).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        verify(f.relay).completeWithError(any(), eq("SESSION_BUSY"), anyString());
    }

    @Test
    void renewalAlsoProtectsDatabasePreparation() {
        Fixture f = new Fixture();
        when(f.agents.getPublishedVersion(1L)).thenAnswer(inv -> {
            f.advanceAndRenew(400);
            f.advanceAndRenew(400);
            f.now.addAndGet(400);
            f.bridge.chat(request());
            return f.version;
        });

        f.bridge.chat(request());

        verify(f.grpc, times(1)).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        verify(f.relay).completeWithError(any(), eq("SESSION_BUSY"), anyString());
    }

    @Test
    void losingTheLeaseCancelsTheUpstreamAndStopsRenewal() {
        Fixture f = new Fixture();
        f.bridge.chat(request());
        f.renewalResult = 0L;

        f.advanceAndRenew(400);

        assertTrue(f.context.get().isCancelled());
        verify(f.relay).completeWithError(any(), eq("SESSION_LOCK_LOST"), anyString());
        verify(f.timer).cancel(false);
        assertEquals(2, f.bridge.availableInFlightPermits());
    }

    @Test
    void completionCancelsTheTimerAndUnlocksOnlyItsToken() {
        Fixture f = new Fixture();
        f.bridge.chat(request());

        f.done.get().accept("answer");

        verify(f.timer).cancel(false);
        verify(f.redis).execute(argThat(script -> script.getScriptAsString().contains("redis.call('del'")),
                eq(List.of("session:lock:one-session")), anyString());
        verify(f.redis, never()).delete(anyString());
        assertEquals(2, f.bridge.availableInFlightPermits());
    }

    @Test
    void cancelledPreparationNeverStartsTheEngine() {
        Fixture f = new Fixture();
        when(f.agents.getPublishedVersion(1L)).thenAnswer(inv -> {
            f.renewalResult = 0L;
            f.advanceAndRenew(400);
            return f.version;
        });

        f.bridge.chat(request());

        verifyNoInteractions(f.grpc);
        verify(f.messages, never()).save(any());
        verify(f.relay).completeWithError(any(), eq("SESSION_LOCK_LOST"), anyString());
        verify(f.timer).cancel(false);
        assertEquals(2, f.bridge.availableInFlightPermits());
    }

    @Test
    void redisRenewalFailureCancelsTheStream() {
        Fixture f = new Fixture();
        f.bridge.chat(request());
        doThrow(new IllegalStateException("Redis unavailable")).when(f.redis)
                .execute(any(DefaultRedisScript.class), anyList(), anyString(), anyString());

        f.advanceAndRenew(400);

        assertTrue(f.context.get().isCancelled());
        verify(f.timer).cancel(false);
        assertEquals(2, f.bridge.availableInFlightPermits());
    }

    @Test
    void disconnectStopsTheTimerAndReleasesTheLock() {
        Fixture f = new Fixture();
        f.bridge.chat(request());

        f.context.get().cancel(null);

        verify(f.timer).cancel(false);
        verify(f.redis).execute(argThat(script -> script.getScriptAsString().contains("redis.call('del'")),
                anyList(), anyString());
    }

    @Test
    void cancelledTimersAreRemovedFromTheSharedScheduler() {
        ScheduledThreadPoolExecutor scheduler = (ScheduledThreadPoolExecutor)
                new ChatExecutorConfig().sessionLockScheduler();
        try {
            for (int i = 0; i < 250; i++) {
                scheduler.scheduleWithFixedDelay(() -> {}, 1, 1, TimeUnit.DAYS).cancel(false);
            }
            assertEquals(2, scheduler.getCorePoolSize());
            assertTrue(scheduler.getQueue().isEmpty());
        } finally {
            scheduler.shutdownNow();
        }
    }

    @SuppressWarnings("unchecked")
    private static class Fixture {
        final StringRedisTemplate redis = mock(StringRedisTemplate.class);
        final ScheduledExecutorService scheduler = mock(ScheduledExecutorService.class);
        final ScheduledFuture<?> timer = mock(ScheduledFuture.class);
        final AtomicReference<Runnable> renewal = new AtomicReference<>();
        final AtomicLong now = new AtomicLong();
        final AtomicLong expiry = new AtomicLong();
        final AgentService agents = mock(AgentService.class);
        final AgentVersionEntity version = new AgentVersionEntity();
        final MessageRepository messages = mock(MessageRepository.class);
        final ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        final ChatSseRelay relay = mock(ChatSseRelay.class);
        final AtomicReference<Context.CancellableContext> context = new AtomicReference<>();
        final AtomicReference<Consumer<String>> done = new AtomicReference<>();
        final ChatBridgeService bridge;
        Long renewalResult = 1L;

        Fixture() {
            ValueOperations<String, String> values = mock(ValueOperations.class);
            when(redis.opsForValue()).thenReturn(values);
            when(values.setIfAbsent(anyString(), anyString(), any(Duration.class))).thenAnswer(inv -> {
                if (expiry.get() > now.get()) return false;
                Duration ttl = inv.getArgument(2);
                expiry.set(now.get() + ttl.toMillis());
                return true;
            });
            when(redis.execute(any(DefaultRedisScript.class), anyList(), anyString(), anyString()))
                    .thenAnswer(inv -> {
                        expiry.set(now.get() + Long.parseLong(inv.getArgument(3)));
                        return renewalResult;
                    });
            doAnswer(inv -> {
                renewal.set(inv.getArgument(0));
                return timer;
            }).when(scheduler).scheduleWithFixedDelay(any(), anyLong(), anyLong(), eq(TimeUnit.MILLISECONDS));
            version.setVersion(1);
            when(agents.getPublishedVersion(1L)).thenReturn(version);
            when(messages.findBySessionIdOrderByIdAsc(anyString())).thenReturn(List.of());
            when(messages.reserveUserRequest(anyString(), anyString(), anyString(), anyString())).thenAnswer(inv -> {
                var question = new MessageEntity(); question.setSessionId(inv.getArgument(0)); question.setRole("user");
                question.setContent(inv.getArgument(1)); question.setTraceId(inv.getArgument(2)); question.setRequestKey(inv.getArgument(3));
                return Optional.of(question);
            });
            ChatCommandService commands = new ChatCommandService(mock(SessionRepository.class), messages,
                    agents, redis, new ObjectMapper(), 1, scheduler);
            bridge = new ChatBridgeService(commands, grpc, relay, new DirectExecutor(), 2);
            doAnswer(inv -> {
                context.set(inv.getArgument(3));
                done.set(inv.getArgument(5));
                return null;
            }).when(grpc).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        }

        void advanceAndRenew(long millis) {
            now.addAndGet(millis);
            renewal.get().run();
        }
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
