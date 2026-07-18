package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.grpc.AgentDefinition;
import com.agentplatform.admin.grpc.AgentEngineGrpc;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.grpc.HistoryMessage;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.grpc.ManagedChannel;
import io.grpc.stub.StreamObserver;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.http.MediaType;
import org.springframework.stereotype.Service;
import org.springframework.web.servlet.mvc.method.annotation.SseEmitter;

import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicReference;

@Service
public class ChatBridgeService {

    private static final Logger log = LoggerFactory.getLogger(ChatBridgeService.class);

    private final ManagedChannel channel;
    private final SessionRepository sessionRepo;
    private final MessageRepository messageRepo;
    private final AgentService agentService;
    private final StringRedisTemplate redis;
    private final ObjectMapper mapper = new ObjectMapper();
    private final long lockTtlSeconds;

    public ChatBridgeService(ManagedChannel channel,
                               SessionRepository sessionRepo,
                               MessageRepository messageRepo,
                               AgentService agentService,
                               StringRedisTemplate redis,
                               @Value("${agent.chat.session-lock-ttl-seconds:120}") long lockTtlSeconds) {
        this.channel = channel;
        this.sessionRepo = sessionRepo;
        this.messageRepo = messageRepo;
        this.agentService = agentService;
        this.redis = redis;
        this.lockTtlSeconds = lockTtlSeconds;
    }

    /**
     * 对话入口：gRPC stream -> SSE 事件流，消息落库。
     * SSE 事件名与引擎 AgentEvent 类型对齐（thought/tool_call/...）。
     * 支持 Last-Event-ID / resumeFromSeq 续传（at-least-once，允许重复）。
     */
    public SseEmitter chat(ChatRequest req) {
        SseEmitter emitter = new SseEmitter(120_000L);
        new Thread(() -> runChat(req, emitter)).start();
        return emitter;
    }

    private void runChat(ChatRequest req, SseEmitter emitter) {
        String sessionId = req.getSessionId();
        if (sessionId == null || sessionId.isBlank()) {
            sessionId = UUID.randomUUID().toString().replace("-", "");
        }
        final String sid = sessionId;
        final boolean isResume = req.getResumeFromSeq() != null && req.getResumeFromSeq() > 0;

        String lockKey = "session:lock:" + sid;
        Boolean locked = tryLock(lockKey);
        if (locked == null) {
            completeWithError(emitter, "REDIS_UNAVAILABLE", "Redis 不可用，拒绝无锁执行（fail-closed）");
            return;
        }
        if (!locked) {
            completeWithError(emitter, "SESSION_BUSY", "会话忙，请稍后再试（同 session 并发消息被串行化）");
            return;
        }

        try {
            AgentVersionEntity version = agentService.getPublishedVersion(req.getAgentId());
            ensureSession(sid, req, version);

            // 续传不重复落库用户消息
            if (!isResume) {
                saveMessage(sid, "user", req.getMessage(), null, null, null);
            }

            List<HistoryMessage> history = buildHistory(sid);
            final String traceId = UUID.randomUUID().toString().replace("-", "");
            final String requestId = (req.getRequestId() == null || req.getRequestId().isBlank())
                    ? UUID.randomUUID().toString().replace("-", "")
                    : req.getRequestId();

            AgentRequest.Builder grpcBuilder = AgentRequest.newBuilder()
                    .setSessionId(sid)
                    .setAgentId(String.valueOf(req.getAgentId()))
                    .setAgentVersion(version.getVersion())
                    .setUserMessage(req.getMessage() != null ? req.getMessage() : "")
                    .setTraceId(traceId)
                    .setRequestId(requestId)
                    .setDefinition(toProtoDefinition(version))
                    .addAllHistory(history);
            if (req.getRunId() != null && !req.getRunId().isBlank()) {
                grpcBuilder.setRunId(req.getRunId());
            }
            if (isResume) {
                grpcBuilder.setResumeFromSeq(req.getResumeFromSeq());
            }
            AgentRequest grpcReq = grpcBuilder.build();

            AgentEngineGrpc.AgentEngineStub stub = AgentEngineGrpc.newStub(channel);
            CountDownLatch done = new CountDownLatch(1);
            AtomicReference<String> finalAnswer = new AtomicReference<>("");

            stub.chat(grpcReq, new StreamObserver<>() {
                @Override
                public void onNext(AgentEvent event) {
                    try {
                        String eventName = eventTypeName(event.getType());
                        SseEmitter.SseEventBuilder sse = SseEmitter.event()
                                .name(eventName)
                                .data(event.getData(), MediaType.APPLICATION_JSON);
                        if (event.getEventSeq() > 0) {
                            sse.id(Long.toString(event.getEventSeq()));
                        }
                        emitter.send(sse);

                        if (event.getType() == AgentEvent.EventType.DONE) {
                            Map<?, ?> payload = mapper.readValue(event.getData(), Map.class);
                            Object ans = payload.get("final_answer");
                            if (ans != null) {
                                finalAnswer.set(ans.toString());
                            }
                        }
                    } catch (Exception e) {
                        log.warn("sse_send_failed", e);
                    }
                }

                @Override
                public void onError(Throwable t) {
                    log.error("grpc_chat_error", t);
                    completeWithError(emitter, "引擎调用失败: " + t.getMessage());
                    done.countDown();
                }

                @Override
                public void onCompleted() {
                    try {
                        String answer = finalAnswer.get();
                        if (!answer.isBlank()) {
                            saveMessage(sid, "assistant", answer, null, null, traceId);
                        }
                        emitter.send(SseEmitter.event().name("session").data(
                                mapper.writeValueAsString(Map.of("session_id", sid))));
                        emitter.complete();
                    } catch (Exception e) {
                        emitter.completeWithError(e);
                    }
                    done.countDown();
                }
            });

            done.await(90, TimeUnit.SECONDS);
        } catch (Exception e) {
            log.error("chat_failed", e);
            completeWithError(emitter, "INTERNAL", e.getMessage());
        } finally {
            unlock(lockKey);
        }
    }

    private void ensureSession(String sessionId, ChatRequest req, AgentVersionEntity version) {
        if (sessionRepo.existsById(sessionId)) {
            return;
        }
        SessionEntity s = new SessionEntity();
        s.setId(sessionId);
        s.setAgentId(req.getAgentId());
        s.setAgentVersion(version.getVersion());
        s.setUserId(req.getUserId() != null ? req.getUserId() : "anonymous");
        sessionRepo.save(s);
    }

    private List<HistoryMessage> buildHistory(String sessionId) {
        List<HistoryMessage> out = new ArrayList<>();
        for (MessageEntity m : messageRepo.findBySessionIdOrderByIdAsc(sessionId)) {
            if ("user".equals(m.getRole()) || "assistant".equals(m.getRole()) || "tool".equals(m.getRole())) {
                HistoryMessage.Builder b = HistoryMessage.newBuilder()
                        .setRole(m.getRole())
                        .setContent(m.getContent() != null ? m.getContent() : "");
                if (m.getToolCalls() != null) {
                    b.setToolCallsJson(m.getToolCalls());
                }
                out.add(b.build());
            }
        }
        // 最后一条 user 消息由 user_message 字段传入，历史里去掉重复的末尾 user
        if (!out.isEmpty() && "user".equals(out.get(out.size() - 1).getRole())) {
            out.remove(out.size() - 1);
        }
        return out;
    }

    private AgentDefinition toProtoDefinition(AgentVersionEntity v) {
        AgentDefinition.Builder b = AgentDefinition.newBuilder()
                .setSystemPrompt(v.getSystemPrompt())
                .setModel(v.getModel())
                .setTemperature(v.getTemperature())
                .setMode(v.getMode())
                .setMaxIterations(v.getMaxIterations());
        if (v.getToolIds() != null) {
            for (Long id : v.getToolIds()) {
                if (id != null) b.addToolIds(id);
            }
        }
        if (v.getKbIds() != null) {
            for (Long id : v.getKbIds()) {
                if (id != null) b.addKbIds(id);
            }
        }
        if (v.getMcpServers() != null) {
            for (String s : v.getMcpServers()) {
                if (s != null) b.addMcpServers(s);
            }
        }
        return b.build();
    }

    private void saveMessage(String sessionId, String role, String content,
                             String toolCalls, String toolResults, String traceId) {
        MessageEntity m = new MessageEntity();
        m.setSessionId(sessionId);
        m.setRole(role);
        m.setContent(content != null ? content : "");
        m.setToolCalls(toolCalls);
        m.setToolResults(toolResults);
        m.setTraceId(traceId);
        messageRepo.save(m);
    }

    /**
     * @return true 获得锁；false 锁冲突；null Redis 不可用（fail-closed）
     */
    private Boolean tryLock(String key) {
        try {
            Boolean ok = redis.opsForValue().setIfAbsent(key, "1", Duration.ofSeconds(lockTtlSeconds));
            return Boolean.TRUE.equals(ok);
        } catch (Exception e) {
            log.error("redis_lock_unavailable fail-closed: {}", e.getMessage());
            return null;
        }
    }

    private void unlock(String key) {
        try {
            redis.delete(key);
        } catch (Exception ignored) {
        }
    }

    private String eventTypeName(AgentEvent.EventType type) {
        return switch (type) {
            case THOUGHT -> "thought";
            case TOOL_CALL -> "tool_call";
            case TOOL_RESULT -> "tool_result";
            case CONFIRM_REQUEST -> "confirm_request";
            case TOKEN -> "token";
            case DONE -> "done";
            case ERROR -> "error";
            default -> "unknown";
        };
    }

    private void completeWithError(SseEmitter emitter, String msg) {
        completeWithError(emitter, "INTERNAL", msg);
    }

    private void completeWithError(SseEmitter emitter, String code, String msg) {
        try {
            emitter.send(SseEmitter.event().name("error").data(
                    mapper.writeValueAsString(Map.of(
                            "code", code != null ? code : "INTERNAL",
                            "message", msg != null ? msg : ""))));
        } catch (Exception ignored) {
        }
        emitter.completeWithError(new RuntimeException(msg));
    }
}
