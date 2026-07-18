package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.grpc.AgentEngineGrpc;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import io.grpc.ManagedChannel;
import io.grpc.stub.StreamObserver;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Component;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

/**
 * 引擎 gRPC Chat 流客户端。
 */
@Component
public class ChatGrpcClient {

    private static final Logger log = LoggerFactory.getLogger(ChatGrpcClient.class);

    private final ManagedChannel channel;
    private final ChatSseRelay sseRelay;

    public ChatGrpcClient(ManagedChannel channel, ChatSseRelay sseRelay) {
        this.channel = channel;
        this.sseRelay = sseRelay;
    }

    /**
     * 订阅引擎事件流，转发 SSE；返回最终回答（可能为空）。
     */
    public String streamChat(AgentRequest request, SseEmitter emitter, Consumer<AgentEvent> onEvent) throws InterruptedException {
        AgentEngineGrpc.AgentEngineStub stub = AgentEngineGrpc.newStub(channel);
        CountDownLatch done = new CountDownLatch(1);
        AtomicReference<String> finalAnswer = new AtomicReference<>("");
        AtomicReference<Throwable> error = new AtomicReference<>();

        stub.chat(request, new StreamObserver<>() {
            @Override
            public void onNext(AgentEvent event) {
                sseRelay.sendEvent(emitter, event);
                String ans = sseRelay.extractFinalAnswer(event);
                if (ans != null) {
                    finalAnswer.set(ans);
                }
                if (onEvent != null) {
                    onEvent.accept(event);
                }
            }

            @Override
            public void onError(Throwable t) {
                log.error("grpc_chat_error", t);
                error.set(t);
                done.countDown();
            }

            @Override
            public void onCompleted() {
                done.countDown();
            }
        });

        boolean finished = done.await(90, TimeUnit.SECONDS);
        if (!finished) {
            throw new IllegalStateException("引擎调用超时");
        }
        if (error.get() != null) {
            throw new IllegalStateException("引擎调用失败: " + error.get().getMessage(), error.get());
        }
        return finalAnswer.get();
    }
}
