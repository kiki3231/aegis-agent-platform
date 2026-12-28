package com.agentplatform.admin.service.chat;

import com.agentplatform.admin.dto.ChatRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.entity.MessageEntity;
import com.agentplatform.admin.entity.SessionEntity;
import com.agentplatform.admin.grpc.AgentDefinition;
import com.agentplatform.admin.grpc.AgentEvent;
import com.agentplatform.admin.grpc.AgentRequest;
import com.agentplatform.admin.grpc.HistoryMessage;
import com.agentplatform.admin.grpc.WorkerRef;
import com.agentplatform.admin.repository.MessageRepository;
import com.agentplatform.admin.repository.SessionRepository;
import com.agentplatform.admin.security.SessionAccess;
import java.util.Objects;
import com.agentplatform.admin.service.AgentService;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Qualifier;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.data.redis.core.StringRedisTemplate;
import org.springframework.data.redis.core.script.DefaultRedisScript;
import org.springframework.stereotype.Service;

import java.time.Duration;
import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.HashMap;
import java.util.Comparator;
import java.util.concurrent.ScheduledExecutorService;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * Chat 命令侧：会话锁、落库、组装 gRPC AgentRequest。
 */
@Service
public class ChatCommandService {

    private static final Logger log = LoggerFactory.getLogger(ChatCommandService.class);
    private static final DefaultRedisScript<Long> UNLOCK_SCRIPT = new DefaultRedisScript<>(
            "if redis.call('get', KEYS[1]) == ARGV[1] then return redis.call('del', KEYS[1]) else return 0 end",
            Long.class
    );

    private static final DefaultRedisScript<Long> RENEW_SCRIPT = new DefaultRedisScript<>(
            "if redis.call('get', KEYS[1]) == ARGV[1] then return redis.call('pexpire', KEYS[1], ARGV[2]) else return 0 end",
            Long.class
    );

    private final SessionRepository sessionRepo;
    private final MessageRepository messageRepo;
    private final AgentService agentService;
    private final StringRedisTemplate redis;
    private final ObjectMapper mapper;
    private final long lockTtlSeconds;
    private final ScheduledExecutorService lockScheduler;

    public ChatCommandService(SessionRepository sessionRepo,
                              MessageRepository messageRepo,
                              AgentService agentService,
                              StringRedisTemplate redis,
                              ObjectMapper mapper,
                              @Value("${agent.chat.session-lock-ttl-seconds:120}") long lockTtlSeconds,
                              @Qualifier("sessionLockScheduler") ScheduledExecutorService lockScheduler) {
        this.sessionRepo = sessionRepo;
        this.messageRepo = messageRepo;
        this.agentService = agentService;
        this.redis = redis;
        this.mapper = mapper;
        this.lockTtlSeconds = Math.max(1, lockTtlSeconds);
        this.lockScheduler = lockScheduler;
    }

    public SessionLease acquireSession(ChatRequest req, String userId, boolean admin, Runnable onLost) {
        String sessionId = req.getSessionId();
        if (sessionId == null || sessionId.isBlank()) {
            sessionId = compactUuid();
        }
        verifyExistingSession(sessionId, req.getAgentId(), userId, admin);
        String lockKey = "session:lock:" + sessionId;
        String lockToken = compactUuid();

        Boolean locked = tryLock(lockKey, lockToken);
        if (locked == null) {
            throw new ChatCommandException("REDIS_UNAVAILABLE", "Redis 不可用，拒绝无锁执行（fail-closed）");
        }
        if (!locked) {
            throw new ChatCommandException("SESSION_BUSY", "会话忙，请稍后再试（同 session 并发消息被串行化）");
        }

        SessionLease lease = new SessionLease(sessionId, lockKey, lockToken, admin, onLost);
        try {
            lease.start();
            return lease;
        } catch (RuntimeException e) {
            lease.close();
            throw e;
        }
    }

    public PreparedChat prepare(ChatRequest req, String userId, SessionLease lease) {
        String sessionId = lease.sessionId;
        boolean isResume = req.getResumeFromSeq() != null && req.getResumeFromSeq() > 0;
        try {
            lease.checkActive();
            AgentVersionEntity version = agentService.getPublishedVersion(req.getAgentId());
            lease.checkActive();
            ensureSession(sessionId, req, version, userId, lease.admin);
            lease.checkActive();
            String requestId = (req.getRequestId() == null || req.getRequestId().isBlank())
                    ? compactUuid()
                    : req.getRequestId();
            RequestIdentity identity = resolveRequestIdentity(sessionId, req, requestId);
            String traceId = identity.traceId();

            AgentRequest.Builder grpcBuilder = AgentRequest.newBuilder()
                    .setSessionId(sessionId)
                    .setAgentId(String.valueOf(req.getAgentId()))
                    .setAgentVersion(version.getVersion())
                    .setUserMessage(identity.message())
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
            lease.checkActive();
            return new PreparedChat(sessionId, lease.key, lease.token, traceId, isResume, grpcBuilder.build());
        } catch (RuntimeException e) {
            lease.close();
            throw e;
        }
    }

    private RequestIdentity resolveRequestIdentity(String sessionId, ChatRequest request, String requestId) {
        var run = messageRepo.findRunRequestIdentity(requestId);
        if (run.isPresent()) {
            try {
                JsonNode stored = mapper.readTree(run.get());
                if (!sessionId.equals(stored.path("session_id").asText())
                        || !String.valueOf(request.getAgentId()).equals(stored.path("agent_id").asText())) {
                    throw requestConflict();
                }
                return new RequestIdentity(stored.path("user_message").asText(""), stored.path("trace_id").asText(""));
            } catch (java.io.IOException e) {
                throw new IllegalStateException("invalid persisted request identity", e);
            }
        }
        if (request.getRunId() != null && !request.getRunId().isBlank() && messageRepo.runIdExists(request.getRunId())) {
            throw new ChatCommandException("REQUEST_CONFLICT", "run_id 已绑定其他请求");
        }
        var user = messageRepo.reserveUserRequest(sessionId,
                request.getMessage() == null ? "" : request.getMessage(), compactUuid(), requestId);
        if (user.isEmpty()) throw requestConflict();
        if (!sessionId.equals(user.get().getSessionId())) throw requestConflict();
        return new RequestIdentity(user.get().getContent(), user.get().getTraceId());
    }

    private static ChatCommandException requestConflict() {
        return new ChatCommandException("REQUEST_CONFLICT", "request_id 已绑定其他会话或 Agent");
    }

    private record RequestIdentity(String message, String traceId) {}

    public void saveAssistant(String sessionId, String answer, String traceId) {
        if (answer == null || answer.isBlank()) {
            return;
        }
        saveMessage(sessionId, "assistant", answer, null, null, traceId);
    }

    public boolean saveCompletedAssistant(PreparedChat prepared, String answer) {
        String requestId = prepared.request().getRequestId();
        if (requestId.isBlank()) {
            throw new IllegalArgumentException("request_id is required for completion persistence");
        }
        String completionKey = "request:" + requestId;
        String completionTrace = prepared.traceId();
        var stored = messageRepo.findCompletedAnswer(prepared.sessionId(), prepared.request().getAgentId(), requestId);
        if (stored.isPresent()) {
            try {
                JsonNode completion = mapper.readTree(stored.get());
                String runId = completion.path("run_id").asText();
                if (runId.isBlank()) throw new IllegalStateException("completed run has no id");
                completionKey = "run:" + runId;
                if (!completion.path("trace_id").asText("").isBlank()) completionTrace = completion.path("trace_id").asText();
                answer = completion.path("final_answer").asText("");
                materializeCompletedToolEvents(prepared);
            } catch (java.io.IOException e) {
                throw new IllegalStateException("invalid persisted completion", e);
            }
        }
        if (answer != null && !answer.isBlank()) {
            messageRepo.insertAssistantIfAbsent(prepared.sessionId(), answer, completionTrace, completionKey);
        }
        return stored.isPresent();
    }

    public void persistReactEvent(String sessionId, AgentEvent event, String traceId) {
        persistReactEvent(sessionId, event, traceId, null);
    }

    public void persistReactEvent(PreparedChat prepared, AgentEvent event) {
        persistReactEvent(prepared.sessionId(), event, prepared.traceId(), prepared.request().getRequestId());
    }

    private void persistReactEvent(String sessionId, AgentEvent event, String traceId, String requestId) {
        if (sessionId == null || sessionId.isBlank() || event == null) {
            return;
        }
        if (!event.getAgentName().isEmpty()) return;
        try {
            String eventKey = eventKey(event, requestId);
            switch (event.getType()) {
                case TOOL_CALL -> persistToolCall(sessionId, event.getData(), traceId, eventKey);
                case TOOL_RESULT -> persistToolResult(sessionId, event.getData(), traceId, eventKey);
                default -> {
                    // thought / token / confirm / done / error 不作为 history 中间轮次
                }
            }
        } catch (Exception e) {
            throw new IllegalStateException("react event persistence failed for " + event.getType(), e);
        }
    }

    private static String eventKey(AgentEvent event, String requestId) {
        if (event.getEventSeq() <= 0) return null;
        String source = event.getRunId();
        if (source.isBlank() && requestId != null && !requestId.isBlank()) source = "request:" + requestId;
        return source.isBlank() ? null : "event:" + source + ":" + event.getEventSeq();
    }

    private void materializeCompletedToolEvents(PreparedChat prepared) throws java.io.IOException {
        for (String encoded : messageRepo.findCompletedToolEvents(prepared.sessionId(),
                prepared.request().getAgentId(), prepared.request().getRequestId())) {
            JsonNode stored = mapper.readTree(encoded);
            var event = AgentEvent.newBuilder().setRunId(stored.path("run_id").asText())
                    .setEventSeq(stored.path("event_seq").asLong())
                    .setType("tool_call".equals(stored.path("event_type").asText())
                            ? AgentEvent.EventType.TOOL_CALL : AgentEvent.EventType.TOOL_RESULT)
                    .setData(stored.path("data").toString()).build();
            String trace = stored.path("trace_id").asText("");
            persistReactEvent(prepared.sessionId(), event, trace.isBlank() ? prepared.traceId() : trace,
                    prepared.request().getRequestId());
        }
    }

    public void unlock(String key, String token) {
        if (redis == null || key == null || token == null) {
            return;
        }
        try {
            redis.execute(UNLOCK_SCRIPT, Collections.singletonList(key), token);
        } catch (Exception e) {
            log.warn("redis_unlock_failed key={} err={}", key, e.getMessage());
        }
    }

    public final class SessionLease implements AutoCloseable {
        private final String sessionId;
        private final String key;
        private final String token;
        private final Runnable onLost;
        private final boolean admin;
        private final AtomicBoolean closed = new AtomicBoolean();
        private final AtomicBoolean unlocked = new AtomicBoolean();
        private volatile ScheduledFuture<?> renewal;

        private SessionLease(String sessionId, String key, String token, boolean admin, Runnable onLost) {
            this.sessionId = sessionId;
            this.key = key;
            this.token = token;
            this.onLost = onLost;
            this.admin = admin;
        }

        private void start() {
            long intervalMillis = Math.max(1, Duration.ofSeconds(lockTtlSeconds).toMillis() / 3);
            renewal = lockScheduler.scheduleWithFixedDelay(this::renew, intervalMillis,
                    intervalMillis, TimeUnit.MILLISECONDS);
            if (closed.get()) renewal.cancel(false);
        }

        private void renew() {
            if (closed.get()) return;
            boolean renewed;
            try {
                renewed = Long.valueOf(1).equals(redis.execute(RENEW_SCRIPT,
                        Collections.singletonList(key), token,
                        String.valueOf(Duration.ofSeconds(lockTtlSeconds).toMillis())));
            } catch (Exception e) {
                log.warn("redis_lock_renew_failed key={} err={}", key, e.getMessage());
                renewed = false;
            }
            if (!renewed && closed.compareAndSet(false, true)) {
                if (renewal != null) renewal.cancel(false);
                onLost.run();
            }
        }

        private void checkActive() {
            if (closed.get()) {
                throw new ChatCommandException("SESSION_LOCK_LOST", "会话锁已失效，请稍后重试");
            }
        }

        public void stopRenewal() {
            if (closed.compareAndSet(false, true) && renewal != null) renewal.cancel(false);
        }

        @Override
        public void close() {
            stopRenewal();
            if (unlocked.compareAndSet(false, true)) unlock(key, token);
        }
    }

    private Boolean tryLock(String key, String token) {
        try {
            Boolean ok = redis.opsForValue().setIfAbsent(key, token, Duration.ofSeconds(lockTtlSeconds));
            return Boolean.TRUE.equals(ok);
        } catch (Exception e) {
            log.error("redis_lock_unavailable fail-closed: {}", e.getMessage());
            return null;
        }
    }

    private boolean verifyExistingSession(String sessionId, Long agentId, String userId, boolean admin) {
        var existing = sessionRepo.findById(sessionId);
        if (existing.isEmpty()) return false;
        SessionEntity session = existing.get();
        if (!SessionAccess.mayAccess(session, userId, admin)) {
            throw new ChatCommandException("FORBIDDEN", "无权访问该会话");
        }
        if (!Objects.equals(session.getAgentId(), agentId)) {
            throw new ChatCommandException("REQUEST_CONFLICT", "会话已绑定其他 Agent，请创建新会话");
        }
        return true;
    }

    private void ensureSession(String sessionId, ChatRequest req, AgentVersionEntity version, String userId, boolean admin) {
        if (verifyExistingSession(sessionId, req.getAgentId(), userId, admin)) return;
        SessionEntity s = new SessionEntity();
        s.setId(sessionId);
        s.setAgentId(req.getAgentId());
        s.setAgentVersion(version.getVersion());
        s.setUserId(userId != null && !userId.isBlank() ? userId : "anonymous");
        sessionRepo.save(s);
    }

    List<HistoryMessage> buildHistory(String sessionId) {
        List<HistoryMessage> out = new ArrayList<>();
        for (MessageEntity m : orderedMessages(messageRepo.findBySessionIdOrderByIdAsc(sessionId))) {
            if (!("user".equals(m.getRole()) || "assistant".equals(m.getRole()) || "tool".equals(m.getRole()))) {
                continue;
            }
            HistoryMessage next = toHistoryMessage(m);
            if (isAssistantToolCalls(next) && !out.isEmpty() && isAssistantToolCalls(out.get(out.size() - 1))) {
                HistoryMessage merged = mergeAssistantToolCalls(out.get(out.size() - 1), next);
                out.set(out.size() - 1, merged);
            } else {
                out.add(next);
            }
        }
        if (!out.isEmpty() && "user".equals(out.get(out.size() - 1).getRole())) {
            out.remove(out.size() - 1);
        }
        return out;
    }

    private static List<MessageEntity> orderedMessages(List<MessageEntity> messages) {
        Map<String, Integer> anchors = new HashMap<>();
        Map<String, String> traceRuns = new HashMap<>();
        var ambiguousTraces = new java.util.HashSet<String>();
        for (var message : messages) {
            String run = historyRun(message.getCompletionKey());
            String trace = message.getTraceId();
            if (run != null && trace != null && !trace.isBlank()) {
                String previous = traceRuns.putIfAbsent(trace, run);
                if (previous != null && !previous.equals(run)) ambiguousTraces.add(trace);
            }
        }
        ambiguousTraces.forEach(traceRuns::remove);
        Map<MessageEntity, Integer> positions = new java.util.IdentityHashMap<>();
        for (int i = 0; i < messages.size(); i++) {
            var message = messages.get(i);
            positions.put(message, i);
            String run = historyRun(message, traceRuns);
            if (run != null) anchors.putIfAbsent(run, i);
        }
        var ordered = new ArrayList<>(messages);
        ordered.sort(Comparator.<MessageEntity>comparingInt(message -> {
            String run = historyRun(message, traceRuns);
            return run == null ? positions.get(message) : anchors.get(run);
        }).thenComparingLong(message -> "user".equals(message.getRole()) ? 0 : historySeq(message.getCompletionKey()))
                .thenComparingInt(positions::get));
        return ordered;
    }

    private static String historyRun(MessageEntity message, Map<String, String> traceRuns) {
        String run = historyRun(message.getCompletionKey());
        if (run != null) return run;
        return "user".equals(message.getRole()) ? traceRuns.get(message.getTraceId()) : null;
    }

    private static String historyRun(String key) {
        if (key == null) return null;
        if (key.startsWith("run:")) return key.substring(4);
        if (key.startsWith("request:")) return key;
        if (key.startsWith("event:") && historySeq(key) != Long.MAX_VALUE) return key.substring(6, key.lastIndexOf(':'));
        return null;
    }

    private static long historySeq(String key) {
        if (key != null && key.startsWith("event:")) {
            try { return Long.parseLong(key.substring(key.lastIndexOf(':') + 1)); }
            catch (NumberFormatException ignored) { }
        }
        return Long.MAX_VALUE;
    }

    private HistoryMessage toHistoryMessage(MessageEntity m) {
        HistoryMessage.Builder b = HistoryMessage.newBuilder()
                .setRole(m.getRole())
                .setContent(m.getContent() != null ? m.getContent() : "");
        if (m.getToolCalls() != null && !m.getToolCalls().isBlank()) {
            b.setToolCallsJson(m.getToolCalls());
        }
        String callId = extractToolCallId(m);
        if (callId != null && !callId.isBlank()) {
            b.setToolCallId(callId);
        }
        return b.build();
    }

    private static boolean isAssistantToolCalls(HistoryMessage m) {
        return "assistant".equals(m.getRole())
                && (m.getContent() == null || m.getContent().isBlank())
                && m.getToolCallsJson() != null
                && !m.getToolCallsJson().isBlank();
    }

    private HistoryMessage mergeAssistantToolCalls(HistoryMessage a, HistoryMessage b) {
        try {
            JsonNode left = mapper.readTree(a.getToolCallsJson());
            JsonNode right = mapper.readTree(b.getToolCallsJson());
            if (!left.isArray() || !right.isArray()) {
                return b;
            }
            var arr = mapper.createArrayNode();
            left.forEach(arr::add);
            right.forEach(arr::add);
            return a.toBuilder().setToolCallsJson(mapper.writeValueAsString(arr)).build();
        } catch (Exception e) {
            log.warn("tool_calls_merge_failed err={}", e.toString());
            return b;
        }
    }

    private String extractToolCallId(MessageEntity m) {
        if (!"tool".equals(m.getRole()) || m.getToolResults() == null || m.getToolResults().isBlank()) {
            return null;
        }
        try {
            JsonNode n = mapper.readTree(m.getToolResults());
            if (n.hasNonNull("call_id")) {
                return n.get("call_id").asText();
            }
        } catch (Exception ignored) {
        }
        return null;
    }

    private void persistToolCall(String sessionId, String data, String traceId, String eventKey) throws Exception {
        JsonNode payload = mapper.readTree(data != null ? data : "{}");
        String callId = text(payload, "call_id");
        String tool = text(payload, "tool");
        if (callId == null || callId.isBlank() || tool == null || tool.isBlank()) {
            throw new IllegalArgumentException("tool call event requires call_id and tool");
        }
        String args = argumentsAsJsonString(payload.get("arguments"));
        Map<String, Object> fn = new LinkedHashMap<>();
        fn.put("name", tool);
        fn.put("arguments", args);
        Map<String, Object> call = new LinkedHashMap<>();
        call.put("id", callId);
        call.put("type", "function");
        call.put("function", fn);
        saveEventMessage(sessionId, "assistant", "", mapper.writeValueAsString(List.of(call)), null, traceId, eventKey);
    }

    private void persistToolResult(String sessionId, String data, String traceId, String eventKey) throws Exception {
        JsonNode payload = mapper.readTree(data != null ? data : "{}");
        String callId = text(payload, "call_id");
        if (callId == null || callId.isBlank()) {
            throw new IllegalArgumentException("tool result event requires call_id");
        }
        String content = "";
        if (payload.has("result") && !payload.get("result").isNull()) {
            JsonNode result = payload.get("result");
            content = result.isTextual() ? result.asText() : result.toString();
        }
        saveEventMessage(sessionId, "tool", content, null, data, traceId, eventKey);
    }

    private void saveEventMessage(String sessionId, String role, String content, String toolCalls,
                                  String toolResults, String traceId, String eventKey) {
        if (eventKey == null) saveMessage(sessionId, role, content, toolCalls, toolResults, traceId);
        else messageRepo.insertEventIfAbsent(sessionId, role, content, toolCalls, toolResults, traceId, eventKey);
    }

    private String argumentsAsJsonString(JsonNode arguments) throws Exception {
        if (arguments == null || arguments.isNull() || arguments.isMissingNode()) {
            return "{}";
        }
        if (arguments.isTextual()) {
            return arguments.asText();
        }
        return mapper.writeValueAsString(arguments);
    }

    private AgentDefinition toProtoDefinition(AgentVersionEntity v) {
        AgentDefinition.Builder b = AgentDefinition.newBuilder()
                .setSystemPrompt(v.getSystemPrompt() != null ? v.getSystemPrompt() : "")
                .setModel(v.getModel() != null ? v.getModel() : "")
                .setTemperature(v.getTemperature() != null ? v.getTemperature() : 0.7)
                .setMode(v.getMode() != null ? v.getMode() : "single")
                .setMaxIterations(v.getMaxIterations() != null ? v.getMaxIterations() : 10);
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
        for (WorkerRef w : parseWorkers(v.getWorkers())) {
            b.addWorkers(w);
        }
        return b.build();
    }

    /** 将版本表中的 workers JSON 转为 proto（含嵌套 definition 快照）。 */
    List<WorkerRef> parseWorkers(String workersJson) {
        List<WorkerRef> out = new ArrayList<>();
        if (workersJson == null || workersJson.isBlank()) {
            return out;
        }
        try {
            JsonNode root = mapper.readTree(workersJson);
            if (!root.isArray()) {
                log.warn("workers_json_not_array");
                return out;
            }
            for (JsonNode item : root) {
                if (item == null || item.isNull() || !item.isObject()) {
                    continue;
                }
                WorkerRef.Builder wb = WorkerRef.newBuilder();
                String name = text(item, "name");
                if (name == null || name.isBlank()) {
                    continue;
                }
                wb.setName(name);
                String desc = text(item, "description");
                if (desc != null) {
                    wb.setDescription(desc);
                }
                String agentId = text(item, "agent_id");
                if (agentId == null) {
                    agentId = text(item, "agentId");
                }
                if (agentId != null) {
                    wb.setAgentId(agentId);
                }
                int ver = intVal(item, "agent_version", intVal(item, "agentVersion", 0));
                if (ver > 0) {
                    wb.setAgentVersion(ver);
                }
                JsonNode def = item.get("definition");
                if (def != null && def.isObject()) {
                    wb.setDefinition(jsonToAgentDefinition(def));
                }
                out.add(wb.build());
            }
        } catch (Exception e) {
            log.warn("workers_parse_failed err={}", e.toString());
        }
        return out;
    }

    private AgentDefinition jsonToAgentDefinition(JsonNode n) {
        AgentDefinition.Builder b = AgentDefinition.newBuilder()
                .setSystemPrompt(textOr(n, "system_prompt", textOr(n, "systemPrompt", "")))
                .setModel(textOr(n, "model", ""))
                .setTemperature(doubleVal(n, "temperature", 0.7))
                .setMode("single") // Worker 禁止再委派
                .setMaxIterations(intVal(n, "max_iterations", intVal(n, "maxIterations", 10)));
        addLongs(b, first(n, "tool_ids", "toolIds"), true);
        addLongs(b, first(n, "kb_ids", "kbIds"), false);
        JsonNode mcps = first(n, "mcp_servers", "mcpServers");
        if (mcps != null && mcps.isArray()) {
            for (JsonNode s : mcps) {
                if (s != null && s.isTextual()) {
                    b.addMcpServers(s.asText());
                }
            }
        }
        // 故意不解析嵌套 workers —— 单层委派
        return b.build();
    }

    private void addLongs(AgentDefinition.Builder b, JsonNode arr, boolean toolIds) {
        if (arr == null || !arr.isArray()) {
            return;
        }
        for (JsonNode x : arr) {
            if (x != null && x.isNumber()) {
                if (toolIds) {
                    b.addToolIds(x.asLong());
                } else {
                    b.addKbIds(x.asLong());
                }
            }
        }
    }

    private static JsonNode first(JsonNode n, String a, String b) {
        JsonNode x = n.get(a);
        if (x != null && !x.isNull()) {
            return x;
        }
        return n.get(b);
    }

    private static String text(JsonNode n, String field) {
        JsonNode v = n.get(field);
        return v == null || v.isNull() ? null : v.asText();
    }

    private static String textOr(JsonNode n, String field, String def) {
        String t = text(n, field);
        return t == null ? def : t;
    }

    private static int intVal(JsonNode n, String field, int def) {
        JsonNode v = n.get(field);
        return v == null || v.isNull() || !v.isNumber() ? def : v.asInt();
    }

    private static double doubleVal(JsonNode n, String field, double def) {
        JsonNode v = n.get(field);
        return v == null || v.isNull() || !v.isNumber() ? def : v.asDouble();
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

    private static String compactUuid() {
        return UUID.randomUUID().toString().replace("-", "");
    }

    public record PreparedChat(String sessionId, String lockKey, String lockToken, String traceId, boolean resume, AgentRequest request) {}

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
