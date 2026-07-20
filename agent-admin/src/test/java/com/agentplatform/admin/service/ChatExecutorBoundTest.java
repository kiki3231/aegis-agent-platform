package com.agentplatform.admin.service;

import org.junit.jupiter.api.Test;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.ThreadPoolExecutor;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.assertTrue;

class ChatExecutorBoundTest {

    @Test
    void saturatedPoolRejectsWithoutSpawningUnboundedThreads() throws Exception {
        AtomicInteger rejected = new AtomicInteger();
        ExecutorService exec = new ThreadPoolExecutor(
                1, 1, 0L, TimeUnit.MILLISECONDS,
                new LinkedBlockingQueue<>(1),
                r -> {
                    Thread t = new Thread(r);
                    t.setDaemon(true);
                    return t;
                },
                (r, e) -> rejected.incrementAndGet());

        CountDownLatch block = new CountDownLatch(1);
        exec.execute(() -> {
            try {
                block.await(2, TimeUnit.SECONDS);
            } catch (InterruptedException ignored) {
            }
        });
        exec.execute(() -> {}); // fill queue
        exec.execute(() -> {}); // should reject
        assertTrue(rejected.get() >= 1, "expected rejection when saturated");
        block.countDown();
        exec.shutdownNow();
    }
}
