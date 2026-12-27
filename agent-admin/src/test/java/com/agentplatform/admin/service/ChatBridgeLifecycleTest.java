package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.service.chat.ChatCommandService;
import com.agentplatform.admin.service.chat.ChatGrpcClient;
import com.agentplatform.admin.service.chat.ChatSseRelay;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.concurrent.AbstractExecutorService;
import java.util.concurrent.RejectedExecutionException;
import java.util.concurrent.TimeUnit;
import java.util.function.Consumer;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyBoolean;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.*;

class ChatBridgeLifecycleTest {

    private final ChatCommandService commands = mock(ChatCommandService.class);
    private final ChatGrpcClient grpc = mock(ChatGrpcClient.class);
    private final ChatSseRelay relay = mock(ChatSseRelay.class);
    private final ChatCommandService.SessionLease lease = mock(ChatCommandService.SessionLease.class);

    @Test
    void announcesSessionBeforeTheFirstEngineEvent() throws Exception {
        prepare(false);
        ChatBridgeService bridge = bridge(new DirectExecutor(false));

        bridge.chat(request());

        var order = inOrder(relay, grpc);
        order.verify(relay).sendSession(any(), eq("session-1"));
        order.verify(grpc).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
    }

    @Test
    void replayDoesNotAppendTheAssistantAgain() {
        prepare(true);
        completeFromEngine();
        ChatBridgeService bridge = bridge(new DirectExecutor(false));

        bridge.chat(request());

        verify(commands, never()).saveAssistant(anyString(), anyString(), anyString());
        verify(commands).saveCompletedAssistant(any(), eq("answer"));
        verify(lease, atLeastOnce()).close();
        assertEquals(1, bridge.availableInFlightPermits());
    }

    @Test
    void executorSaturationStillFinalizesTheRunAndReleasesTheLock() {
        prepare(false);
        completeFromEngine();
        ChatBridgeService bridge = bridge(new DirectExecutor(true));

        bridge.chat(request());

        verify(commands).saveCompletedAssistant(any(), eq("answer"));
        verify(lease, atLeastOnce()).close();
        assertEquals(1, bridge.availableInFlightPermits());
    }

    @Test
    void synchronousGrpcStartupFailureReleasesTheLock() {
        prepare(false);
        doThrow(new IllegalStateException("channel closed")).when(grpc)
                .streamChatAsync(any(), any(), any(), any(), any(), any(), any());
        ChatBridgeService bridge = bridge(new DirectExecutor(false));

        bridge.chat(request());

        verify(lease, atLeastOnce()).close();
        assertEquals(1, bridge.availableInFlightPermits());
    }

    @Test
    void authoritativeTerminalCompletionAnnouncesTransportEnd() throws Exception {
        prepare(true);
        completeFromEngine();
        when(commands.saveCompletedAssistant(any(), eq("answer"))).thenReturn(true);

        bridge(new DirectExecutor(false)).chat(request());

        verify(relay).sendStreamComplete(any());
    }

    @Test
    void unprovenCompletionDoesNotAnnounceTransportEnd() throws Exception {
        prepare(true);
        completeFromEngine();

        bridge(new DirectExecutor(false)).chat(request());

        verify(relay, never()).sendStreamComplete(any());
    }

    private void prepare(boolean resume) {
        when(commands.acquireSession(any(), any(), anyBoolean(), any())).thenReturn(lease);
        when(commands.prepare(any(), any(), any())).thenReturn(new ChatCommandService.PreparedChat(
                "session-1", "lock", "token", "trace", resume, AgentRequest.getDefaultInstance()));
    }

    private void completeFromEngine() {
        doAnswer(inv -> {
            Consumer<String> done = inv.getArgument(5);
            done.accept("answer");
            return null;
        }).when(grpc).streamChatAsync(any(), any(), any(), any(), any(), any(), any());
    }

    private ChatBridgeService bridge(DirectExecutor executor) {
        return new ChatBridgeService(commands, grpc, relay, executor, 1);
    }

    private static ChatRequest request() {
        ChatRequest req = new ChatRequest();
        req.setAgentId(1L);
        req.setMessage("hello");
        return req;
    }

    private static class DirectExecutor extends AbstractExecutorService {
        private final boolean rejectAfterPrepare;
        private int calls;

        DirectExecutor(boolean rejectAfterPrepare) {
            this.rejectAfterPrepare = rejectAfterPrepare;
        }

        @Override
        public void execute(Runnable command) {
            if (rejectAfterPrepare && calls++ > 0) {
                throw new RejectedExecutionException("saturated");
            }
            command.run();
        }

        @Override public void shutdown() {}
        @Override public List<Runnable> shutdownNow() { return List.of(); }
        @Override public boolean isShutdown() { return false; }
        @Override public boolean isTerminated() { return false; }
        @Override public boolean awaitTermination(long timeout, TimeUnit unit) { return true; }
    }
}
