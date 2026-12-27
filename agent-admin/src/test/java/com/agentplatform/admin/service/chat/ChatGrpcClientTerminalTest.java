package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.grpc.AgentEngineGrpc;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.service.ChatBridgeService;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.grpc.ManagedChannel;
import io.grpc.ManagedChannelBuilder;
import io.grpc.netty.shaded.io.grpc.netty.NettyServerBuilder;
import io.grpc.stub.StreamObserver;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.Timeout;

import java.net.InetSocketAddress;
import java.util.List;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.TimeUnit;

import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.ArgumentMatchers.*;
import static org.mockito.Mockito.*;

@Timeout(20)
class ChatGrpcClientTerminalTest {
    @Test
    void workerDoneThenRootErrorDoesNotSaveTheWorkerAnswer() throws Exception {
        verifyTranscript(List.of(done("worker-a", "worker answer"), AgentEvent.newBuilder()
                .setType(AgentEvent.EventType.ERROR).setData("{\"code\":\"PLANNER_FAILED\"}").build()), null);
    }

    @Test
    void workerOnlyStreamDoesNotSaveTheWorkerAnswer() throws Exception {
        verifyTranscript(List.of(done("worker-a", "worker answer")), null);
    }

    @Test
    void rootDonePersistsItsOwnAnswerAfterWorkerDone() throws Exception {
        verifyTranscript(List.of(done("worker-a", "worker answer"), done("", "root answer")), "root answer");
    }

    private void verifyTranscript(List<AgentEvent> events, String expected) throws Exception {
        var server = NettyServerBuilder.forAddress(new InetSocketAddress("127.0.0.1", 0))
                .addService(new AgentEngineGrpc.AgentEngineImplBase() {
                    @Override
                    public void chat(AgentRequest request, StreamObserver<AgentEvent> observer) {
                        events.forEach(observer::onNext);
                        observer.onCompleted();
                    }
                }).build().start();
        ManagedChannel channel = ManagedChannelBuilder.forAddress("127.0.0.1", server.getPort()).usePlaintext().build();
        ChatGrpcClient client = new ChatGrpcClient(channel, new ChatSseRelay(new ObjectMapper()), 10);
        try {
            MessageRepository messages = mock(MessageRepository.class);
            ChatCommandService commands = spy(new ChatCommandService(null, messages, null, null,
                    new ObjectMapper(), 120, mock(ScheduledExecutorService.class)));
            var lease = mock(ChatCommandService.SessionLease.class);
            doReturn(lease).when(commands).acquireSession(any(), any(), anyBoolean(), any());
            AgentRequest engineRequest = AgentRequest.newBuilder().setSessionId("supervisor-session")
                    .setAgentId("1").setRequestId("request").build();
            doReturn(new ChatCommandService.PreparedChat("supervisor-session", "key", "token", "trace", false, engineRequest))
                    .when(commands).prepare(any(), any(), any());
            CountDownLatch finalized = new CountDownLatch(1);
            doAnswer(inv -> {
                try { return inv.callRealMethod(); }
                finally { finalized.countDown(); }
            }).when(commands).saveCompletedAssistant(any(), any());
            ExecutorService executor = mock(ExecutorService.class);
            doAnswer(inv -> { ((Runnable) inv.getArgument(0)).run(); return null; }).when(executor).execute(any());
            var bridge = new ChatBridgeService(commands, client, new ChatSseRelay(new ObjectMapper()), executor, 1);

            bridge.chat(new ChatRequest());

            assertTrue(finalized.await(10, TimeUnit.SECONDS));
            if (expected == null) verify(messages, never()).insertAssistantIfAbsent(any(), any(), any(), any());
            else verify(messages).insertAssistantIfAbsent("supervisor-session", expected, "trace", "request:request");
        } finally {
            client.shutdown();
            channel.shutdownNow();
            server.shutdownNow();
            assertTrue(channel.awaitTermination(5, TimeUnit.SECONDS));
            assertTrue(server.awaitTermination(5, TimeUnit.SECONDS));
        }
    }

    private static AgentEvent done(String worker, String answer) {
        return AgentEvent.newBuilder().setType(AgentEvent.EventType.DONE).setAgentName(worker)
                .setData("{\"final_answer\":\"" + answer + "\"}").build();
    }
}
