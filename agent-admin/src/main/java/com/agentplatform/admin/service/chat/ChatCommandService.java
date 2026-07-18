package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.grpc.AgentDefinition;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.grpc.HistoryMessage;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.service.AgentService;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.stereotype.Service;

import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.UUID;

/**
 * Chat 命令侧：会话锁、落库、组装 gRPC AgentRequest。
 */
@Service
public class ChatCommandService {

    private static final Logger log = LoggerFactory.getLogger(ChatCommandService.class);

    private final SessionRepository sessionRepo;
    private final MessageRepository messageRepo;
    private final AgentService agentService;
    private final StringRedisTemplate redis;
    private final long lockTtlSeconds;

    public ChatCommandService(SessionRepository sessionRepo,
                              MessageRepository messageRepo,
                              AgentService agentService,
                              StringRedisTemplate redis,
                              @Value("${agent.chat.session-lock-ttl-seconds:120}") long lockTtlSeconds) {
        this.sessionRepo = sessionRepo;
        this.messageRepo = messageRepo;
        this.agentService = agentService;
        this.redis = redis;
        this.lockTtlSeconds = lockTtlSeconds;
    }

    public PreparedChat prepare(ChatRequest req) {
        String sessionId = req.getSessionId();
        if (sessionId == null || sessionId.isBlank()) {
            sessionId = UUID.randomUUID().toString().replace("-", "");
        }
        boolean isResume = req.getResumeFromSeq() != null && req.getResumeFromSeq() > 0;
        String lockKey = "session:lock:" + sessionId;

        Boolean locked = tryLock(lockKey);
        if (locked == null) {
            throw new ChatCommandException("REDIS_UNAVAILABLE", "Redis 不可用，拒绝无锁执行（fail-closed）");
        }
        if (!locked) {
            throw new ChatCommandException("SESSION_BUSY", "会话忙，请稍后再试（同 session 并发消息被串行化）");
        }

        try {
            AgentVersionEntity version = agentService.getPublishedVersion(req.getAgentId());
            ensureSession(sessionId, req, version);
            if (!isResume) {
                saveMessage(sessionId, "user", req.getMessage(), null, null, null);
            }

            String traceId = UUID.randomUUID().toString().replace("-", "");
            String requestId = (req.getRequestId() == null || req.getRequestId().isBlank())
                    ? UUID.randomUUID().toString().replace("-", "")
                    : req.getRequestId();

            AgentRequest.Builder grpcBuilder = AgentRequest.newBuilder()
                    .setSessionId(sessionId)
                    .setAgentId(String.valueOf(req.getAgentId()))
                    .setAgentVersion(version.getVersion())
                    .setUserMessage(req.getMessage() != null ? req.getMessage() : "")
                    .setTraceId(traceId)
                    .setRequestId(requestId)
                    .setDefinition(toProtoDefinition(version))
                    .addAllHistory(buildHistory(sessionId));
            if (req.getRunId() != null && !req.getRunId().isBlank()) {
                grpcBuilder.setRunId(req.getRunId());
            }
            if (isResume) {
                grpcBuilder.setResumeFromSeq(req.getResumeFromSeq());
            }
            return new PreparedChat(sessionId, lockKey, traceId, isResume, grpcBuilder.build());
        } catch (ChatCommandException e) {
            unlock(lockKey);
            throw e;
        } catch (RuntimeException e) {
            unlock(lockKey);
            throw e;
        }
    }

    public void saveAssistant(String sessionId, String answer, String traceId) {
        if (answer == null || answer.isBlank()) {
            return;
        }
        saveMessage(sessionId, "assistant", answer, null, null, traceId);
    }

    public void unlock(String key) {
        try {
            redis.delete(key);
        } catch (Exception ignored) {
        }
    }

    private Boolean tryLock(String key) {
        try {
            Boolean ok = redis.opsForValue().setIfAbsent(key, "1", Duration.ofSeconds(lockTtlSeconds));
            return Boolean.TRUE.equals(ok);
        } catch (Exception e) {
            log.error("redis_lock_unavailable fail-closed: {}", e.getMessage());
            return null;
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

    public record PreparedChat(String sessionId, String lockKey, String traceId, boolean resume, AgentRequest request) {}

    public static class ChatCommandException extends RuntimeException {
        private final String code;

        public ChatCommandException(String code, String message) {
            super(message);
            this.code = code;
        }

        public String getCode() {
            return code;
        }
    }
}
