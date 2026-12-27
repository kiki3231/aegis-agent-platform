package com.agentplatform.admin.service;

import com.agentplatform.admin.config.ChatExecutorConfig;
import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.OutboxEventEntity;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.OutboxEventRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.etcd.jetcd.KV;
import io.etcd.jetcd.kv.PutResponse;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.Timeout;
import org.springframework.context.annotation.*;
import org.springframework.core.env.MapPropertySource;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.ValueOperations;
import org.springframework.data.redis.core.script.DefaultRedisScript;
import org.springframework.scheduling.annotation.EnableScheduling;
import org.springframework.scheduling.concurrent.ThreadPoolTaskScheduler;
import org.springframework.test.util.ReflectionTestUtils;

import java.time.Duration;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

@Timeout(15)
class SessionSchedulerAcceptanceTest {
    @Test
    void oneSlowRenewalLeavesOtherSessionProtectedWithoutBlockedPublisher() throws Exception {
        verifyHealthySessionRemainsLocked(false, false);
    }

    @Test
    void blockedPublisherMustNotRemoveTheOtherSessionRenewalCapacity() throws Exception {
        verifyHealthySessionRemainsLocked(true, false);
    }

    @Test
    void anExplicitSpringSchedulerIsolatesBlockedPublisherFromLeases() throws Exception {
        verifyHealthySessionRemainsLocked(true, true);
    }

    private void verifyHealthySessionRemainsLocked(boolean blockPublisher, boolean isolatePublisher) throws Exception {
        Probe probe = new Probe(blockPublisher);
        AnnotationConfigApplicationContext context = new AnnotationConfigApplicationContext();
        context.getEnvironment().getPropertySources().addFirst(new MapPropertySource("probe", Map.of("agent.outbox.poll-interval-ms", "10")));
        context.registerBean(Probe.class, () -> probe);
        context.register(SchedulingConfig.class);
        if (isolatePublisher) context.register(IsolatedPublisherConfig.class);
        context.refresh();
        ScheduledExecutorService scheduler = context.getBean("sessionLockScheduler", ScheduledExecutorService.class);
        List<ChatCommandService.SessionLease> leases = new ArrayList<>();
        try {
            assertTrue(probe.publisherEntered.await(3, TimeUnit.SECONDS), "real @Scheduled publisher did not run");
            if (isolatePublisher) assertTrue(probe.publisherThread.get().startsWith("outbox-isolated-"),
                    "publisher uses " + probe.publisherThread.get());
            ChatCommandService commands = probe.commands(scheduler);
            leases.add(commands.acquireSession(request("slow"), "owner", false, () -> {}));
            assertTrue(probe.slowRenewalEntered.await(3, TimeUnit.SECONDS), "slow lease did not reach real scheduler");
            leases.add(commands.acquireSession(request("healthy"), "owner", false, () -> {}));
            Thread.sleep(1_200);
            AtomicReference<ChatCommandService.SessionLease> overlapping = new AtomicReference<>();
            try {
                assertThrows(ChatCommandService.ChatCommandException.class,
                        () -> overlapping.set(commands.acquireSession(request("healthy"), "owner", false, () -> {})),
                        "healthy session expired while its first caller remained active, publisher=" + probe.publisherThread.get()
                                + ", slowRenewal=" + probe.slowThread.get() + ", blockedPublisher=" + blockPublisher);
            } finally {
                if (overlapping.get() != null) leases.add(overlapping.get());
            }
        } finally {
            probe.slowRelease.countDown();
            probe.etcdRelease.complete(mock(PutResponse.class));
            for (var lease : leases) lease.close();
            context.close();
            scheduler.shutdownNow();
            assertTrue(scheduler.awaitTermination(3, TimeUnit.SECONDS));
        }
    }

    @Configuration
    static class IsolatedPublisherConfig {
        @Bean(name = "taskScheduler")
        ThreadPoolTaskScheduler taskScheduler() {
            var scheduler = new ThreadPoolTaskScheduler();
            scheduler.setPoolSize(1);
            scheduler.setThreadNamePrefix("outbox-isolated-");
            scheduler.setDaemon(true);
            return scheduler;
        }
    }

    private static ChatRequest request(String id) {
        ChatRequest request = new ChatRequest();
        request.setSessionId(id);
        request.setAgentId(1L);
        return request;
    }

    @Configuration
    @EnableScheduling
    @Import(ChatExecutorConfig.class)
    static class SchedulingConfig {
        @Bean
        OutboxPublisher publisher(Probe probe) {
            OutboxPublisher publisher = new OutboxPublisher(probe.outbox, new ObjectMapper(), "http://unused.invalid:2379");
            ReflectionTestUtils.setField(publisher, "etcdKv", probe.etcd);
            return publisher;
        }
    }

    static final class LockState {
        final String token;
        long expiry;
        LockState(String token, long expiry) { this.token = token; this.expiry = expiry; }
    }

    static final class Probe {
        final CountDownLatch publisherEntered = new CountDownLatch(1);
        final CountDownLatch slowRenewalEntered = new CountDownLatch(1);
        final CountDownLatch slowRelease = new CountDownLatch(1);
        final AtomicReference<String> publisherThread = new AtomicReference<>();
        final AtomicReference<String> slowThread = new AtomicReference<>();
        final CompletableFuture<PutResponse> etcdRelease = new CompletableFuture<>();
        final OutboxEventRepository outbox = mock(OutboxEventRepository.class);
        final KV etcd = mock(KV.class);
        final StringRedisTemplate redis = mock(StringRedisTemplate.class);
        final Map<String, LockState> locks = new HashMap<>();

        Probe(boolean blockPublisher) {
            OutboxEventEntity event = new OutboxEventEntity();
            event.setEventType(OutboxPublisher.EVENT_TOOL_UPSERT);
            event.setPayload("{\"name\":\"probe\"}");
            when(outbox.lockPending(50)).thenAnswer(inv -> {
                publisherThread.set(Thread.currentThread().getName());
                publisherEntered.countDown();
                return blockPublisher ? List.of(event) : List.of();
            });
            when(etcd.put(any(), any())).thenReturn(etcdRelease);
            ValueOperations<String, String> values = mock(ValueOperations.class);
            when(redis.opsForValue()).thenReturn(values);
            when(values.setIfAbsent(anyString(), anyString(), any(Duration.class))).thenAnswer(inv -> {
                synchronized (locks) {
                    String key = inv.getArgument(0);
                    LockState current = locks.get(key);
                    long now = System.nanoTime();
                    if (current != null && current.expiry > now) return false;
                    locks.put(key, new LockState(inv.getArgument(1), now + ((Duration) inv.getArgument(2)).toNanos()));
                    return true;
                }
            });
            when(redis.execute(any(DefaultRedisScript.class), anyList(), anyString(), anyString())).thenAnswer(inv -> {
                List<String> keys = inv.getArgument(1);
                String key = keys.get(0);
                if (key.endsWith(":slow")) {
                    slowThread.set(Thread.currentThread().getName());
                    slowRenewalEntered.countDown();
                    if (!slowRelease.await(4, TimeUnit.SECONDS)) throw new IllegalStateException("test release timed out");
                }
                synchronized (locks) {
                    LockState current = locks.get(key);
                    if (current == null || !current.token.equals(inv.getArgument(2)) || current.expiry <= System.nanoTime()) return 0L;
                    current.expiry = System.nanoTime() + TimeUnit.MILLISECONDS.toNanos(Long.parseLong(inv.getArgument(3)));
                    return 1L;
                }
            });
            when(redis.execute(any(DefaultRedisScript.class), anyList(), anyString())).thenAnswer(inv -> {
                synchronized (locks) {
                    String key = ((List<String>) inv.getArgument(1)).get(0);
                    LockState current = locks.get(key);
                    if (current != null && current.token.equals(inv.getArgument(2))) locks.remove(key);
                    return 1L;
                }
            });
        }

        ChatCommandService commands(ScheduledExecutorService scheduler) {
            return new ChatCommandService(mock(SessionRepository.class), mock(MessageRepository.class), null,
                    redis, new ObjectMapper(), 1, scheduler);
        }
    }
}
