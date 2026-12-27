package com.agentplatform.admin.config;

import org.springframework.beans.factory.annotation.Value;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.scheduling.concurrent.ThreadPoolTaskScheduler;

import java.util.concurrent.ExecutorService;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledThreadPoolExecutor;
import java.util.concurrent.ThreadFactory;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * Chat SSE 使用有界线程池，过载时拒绝新任务，避免无限 new Thread。
 */
@Configuration
public class ChatExecutorConfig {

    // Keep blocking Outbox publication away from session lease renewals.
    @Bean(name = "taskScheduler")
    public ThreadPoolTaskScheduler taskScheduler() {
        ThreadPoolTaskScheduler scheduler = new ThreadPoolTaskScheduler();
        scheduler.setPoolSize(1);
        scheduler.setThreadNamePrefix("scheduled-");
        scheduler.setDaemon(true);
        scheduler.setRemoveOnCancelPolicy(true);
        return scheduler;
    }

    @Bean(destroyMethod = "shutdown")
    public ScheduledExecutorService sessionLockScheduler() {
        AtomicInteger seq = new AtomicInteger();
        ScheduledThreadPoolExecutor scheduler = new ScheduledThreadPoolExecutor(2, task -> {
            Thread thread = new Thread(task, "chat-lock-" + seq.incrementAndGet());
            thread.setDaemon(true);
            return thread;
        });
        scheduler.setRemoveOnCancelPolicy(true);
        scheduler.setExecuteExistingDelayedTasksAfterShutdownPolicy(false);
        return scheduler;
    }

    @Bean(destroyMethod = "shutdown")
    public ExecutorService chatExecutor(
            @Value("${agent.chat.executor-core-size:4}") int core,
            @Value("${agent.chat.executor-max-size:32}") int max,
            @Value("${agent.chat.executor-queue-size:256}") int queueSize) {
        AtomicInteger seq = new AtomicInteger();
        ThreadFactory tf = r -> {
            Thread t = new Thread(r, "chat-sse-" + seq.incrementAndGet());
            t.setDaemon(true);
            return t;
        };
        return new ThreadPoolExecutor(
                Math.max(1, core),
                Math.max(core, max),
                60L, TimeUnit.SECONDS,
                new LinkedBlockingQueue<>(Math.max(1, queueSize)),
                tf,
                new ThreadPoolExecutor.AbortPolicy());
    }
}
