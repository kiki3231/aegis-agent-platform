package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.grpc.AgentEngineGrpc;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.grpc.SessionRef;
import com.agentplatform.admin.grpc.ToolConfirmation;
import io.grpc.Context;
import io.grpc.ManagedChannel;
import io.grpc.stub.StreamObserver;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Component;
import org.springframework.web.server.ResponseStatusException;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Consumer;

/**
 * 引擎 gRPC Chat 流客户端（支持 CancellableContext 级联取消）。
 */
@Component
public class ChatGrpcClient {

    private static final Logger log = LoggerFactory.getLogger(ChatGrpcClient.class);

    private final ChatSseRelay sseRelay;
    private final AgentEngineGrpc.AgentEngineStub asyncStub;
    private final AgentEngineGrpc.AgentEngineBlockingStub blockingStub;
    private final long streamTimeoutSeconds;

    public ChatGrpcClient(ManagedChannel channel,
                          ChatSseRelay sseRelay,
                          @Value("${agent.engine.grpc-stream-timeout-seconds:150}") long streamTimeoutSeconds) {
        this.sseRelay = sseRelay;
        this.asyncStub = AgentEngineGrpc.newStub(channel);
        this.blockingStub = AgentEngineGrpc.newBlockingStub(channel);
        this.streamTimeoutSeconds = streamTimeoutSeconds > 0 ? streamTimeoutSeconds : 150;
    }

    /**
     * 订阅引擎事件流，转发 SSE；客户端断开或超时时主动 cancel 上游 gRPC 上下文。
     */
    public String streamChat(AgentRequest request,
                             SseEmitter emitter,
                             Context.CancellableContext cancellableContext,
                             Consumer<AgentEvent> onEvent) throws InterruptedException {
        CountDownLatch done = new CountDownLatch(1);
        AtomicReference<String> finalAnswer = new AtomicReference<>("");
        AtomicReference<Throwable> error = new AtomicReference<>();

        cancellableContext.run(() -> asyncStub.chat(request, new StreamObserver<>() {
            @Override
            public void onNext(AgentEvent event) {
                if (Context.current().isCancelled()) {
                    return;
                }
                boolean sent = sseRelay.sendEvent(emitter, event);
                if (!sent) {
                    cancellableContext.cancel(new IllegalStateException("SSE client disconnected"));
                    done.countDown();
                    return;
                }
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
                if (!cancellableContext.isCancelled()) {
                    log.error("grpc_chat_error", t);
                    error.set(t);
                }
                done.countDown();
            }

            @Override
            public void onCompleted() {
                done.countDown();
            }
        }));

        boolean finished = done.await(streamTimeoutSeconds, TimeUnit.SECONDS);
        if (!finished) {
            cancellableContext.cancel(new IllegalStateException("引擎调用超时"));
            throw new IllegalStateException("引擎调用超时（" + streamTimeoutSeconds + "s）");
        }
        if (error.get() != null) {
            throw new IllegalStateException("引擎调用失败: " + error.get().getMessage(), error.get());
        }
        return finalAnswer.get();
    }

    public void cancelSession(String sessionId) {
        if (sessionId == null || sessionId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "sessionId 必填");
        }
        try {
            blockingStub
                    .withDeadlineAfter(10, TimeUnit.SECONDS)
                    .cancelSession(SessionRef.newBuilder().setSessionId(sessionId.trim()).build());
        } catch (ResponseStatusException e) {
            throw e;
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_GATEWAY, "取消会话失败: " + e.getMessage(), e);
        }
    }

    public void confirmToolCall(String sessionId, String callId, boolean approved, String reason) {
        if (sessionId == null || sessionId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "sessionId 必填");
        }
        if (callId == null || callId.isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "callId 必填");
        }
        try {
            blockingStub
                    .withDeadlineAfter(10, TimeUnit.SECONDS)
                    .confirmToolCall(ToolConfirmation.newBuilder()
                            .setSessionId(sessionId.trim())
                            .setCallId(callId.trim())
                            .setApproved(approved)
                            .setReason(reason != null ? reason : "")
                            .build());
        } catch (ResponseStatusException e) {
            throw e;
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_GATEWAY, "确认工具调用失败: " + e.getMessage(), e);
        }
    }
}
