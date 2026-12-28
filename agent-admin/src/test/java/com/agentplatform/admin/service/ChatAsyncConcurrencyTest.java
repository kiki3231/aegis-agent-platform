package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatCommandService.PreparedChat;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.function.Consumer;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.Mockito.*;

/**
 * 证明改造后的 ChatBridgeService 在小线程池（2 线程）下可同时承接 200+ 活跃 SSE 流，
 * 不再受老版阻塞式 CountDownLatch 线程模型（96 上限）限制。
 */
class ChatAsyncConcurrencyTest {

    @Test
    void twoThreadsHandleTwoHundredConcurrentStreams() throws Exception {
        ChatCommandService cmd = mock(ChatCommandService.class);
        ChatGrpcClient grpc = mock(ChatGrpcClient.class);
        ChatSseRelay relay = new ChatSseRelay(new ObjectMapper());
        ExecutorService tinyPool = Executors.newFixedThreadPool(2);

        try {
            int count = 200;
            ChatBridgeService bridge = new ChatBridgeService(cmd, grpc, relay, tinyPool, 250);

            when(cmd.acquireSession(any(), any(), anyBoolean(), any())).thenAnswer(inv -> mock(ChatCommandService.SessionLease.class));
            when(cmd.prepare(any(), any(), any())).thenAnswer(inv -> {
                String sid = "s-" + System.nanoTime();
                return new PreparedChat(sid, "lock:" + sid, "tok", "trace", false, AgentRequest.getDefaultInstance());
            });

            List<Consumer<String>> activeDoneCallbacks = new CopyOnWriteArrayList<>();
            CountDownLatch allStarted = new CountDownLatch(count);
            doAnswer(inv -> {
                Consumer<String> onDone = inv.getArgument(5);
                activeDoneCallbacks.add(onDone);
                allStarted.countDown();
                return null;
            }).when(grpc).streamChatAsync(any(), any(), any(), any(), any(), any(), any());

            List<SseEmitter> emitters = new ArrayList<>(count);
            for (int i = 0; i < count; i++) {
                ChatRequest req = new ChatRequest();
                req.setAgentId(1L);
                req.setMessage("hello " + i);
                emitters.add(bridge.chat(req));
            }

            assertTrue(allStarted.await(5, TimeUnit.SECONDS), "all 200 streams should start on a 2-thread pool");
            assertEquals(50, bridge.availableInFlightPermits());

            // 模拟所有 200 条流完成，确保许可与锁全部回收
            for (Consumer<String> cb : activeDoneCallbacks) {
                cb.accept("ok");
            }

            long deadline = System.currentTimeMillis() + 5000;
            while (bridge.availableInFlightPermits() < 250 && System.currentTimeMillis() < deadline) {
                Thread.sleep(10);
            }
            assertEquals(250, bridge.availableInFlightPermits(), "all permits must be released after completion");
        } finally {
            tinyPool.shutdownNow();
        }
    }
}
