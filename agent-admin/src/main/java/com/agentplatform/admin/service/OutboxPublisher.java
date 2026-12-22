package com.agentplatform.admin.service;

import com.agentplatform.admin.entity.OutboxEventEntity;
import com.agentplatform.admin.repository.OutboxEventRepository;
import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.etcd.jetcd.ByteSequence;
import io.etcd.jetcd.Client;
import io.etcd.jetcd.KV;
import jakarta.annotation.PostConstruct;
import jakarta.annotation.PreDestroy;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.concurrent.TimeUnit;

/**
 * 事务 Outbox 发布器：轮询 PENDING 事件写入 etcd，失败保留 PENDING 以便最终一致。
 */
@Service
public class OutboxPublisher {

    private static final Logger log = LoggerFactory.getLogger(OutboxPublisher.class);
    public static final String ETCD_TOOL_PREFIX = "/agent-platform/tools/";
    public static final String ETCD_MCP_PREFIX = "/agent-platform/mcp-servers/";
    public static final String AGGREGATE_TOOL = "tool";
    public static final String AGGREGATE_MCP = "mcp_server";
    public static final String EVENT_TOOL_UPSERT = "TOOL_UPSERT";
    public static final String EVENT_TOOL_DELETE = "TOOL_DELETE";
    public static final String EVENT_MCP_UPSERT = "MCP_UPSERT";
    public static final String EVENT_MCP_DELETE = "MCP_DELETE";
    public static final String STATUS_PENDING = "PENDING";
    public static final String STATUS_PUBLISHED = "PUBLISHED";

    private final OutboxEventRepository outboxRepo;
    private final ObjectMapper mapper;
    private final String etcdEndpoints;
    private static final TypeReference<Map<String, Object>> MAP_TYPE = new TypeReference<>() {};
    private Client etcdClient;
    private KV etcdKv;
    private volatile boolean etcdInitialized;

    public OutboxPublisher(OutboxEventRepository outboxRepo,
                           ObjectMapper mapper,
                           @Value("${agent.etcd.endpoints:http://localhost:2379}") String etcdEndpoints) {
        this.outboxRepo = outboxRepo;
        this.mapper = mapper;
        this.etcdEndpoints = etcdEndpoints;
    }

    private static final long ETCD_OP_TIMEOUT_SECONDS = 5L;

    @PostConstruct
    void initEtcd() {
        etcdInitialized = true;
        ensureEtcdConnected();
    }

    private synchronized boolean ensureEtcdConnected() {
        if (etcdKv != null) {
            return true;
        }
        if (!etcdInitialized) {
            return false;
        }
        try {
            etcdClient = Client.builder().endpoints(etcdEndpoints).build();
            etcdKv = etcdClient.getKVClient();
            log.info("outbox_etcd_connected endpoints={}", etcdEndpoints);
            return true;
        } catch (Exception e) {
            log.warn("outbox_etcd_unavailable: {} — PENDING 事件将积压直至 etcd 恢复", e.getMessage());
            return false;
        }
    }

    @PreDestroy
    void closeEtcd() {
        if (etcdClient != null) {
            etcdClient.close();
        }
    }

    /** 同事务入队（由业务服务在 @Transactional 内调用）。 */
    public OutboxEventEntity enqueue(String aggregateType, String aggregateId, String eventType, String payloadJson) {
        OutboxEventEntity e = new OutboxEventEntity();
        e.setAggregateType(aggregateType);
        e.setAggregateId(aggregateId);
        e.setEventType(eventType);
        e.setPayload(payloadJson != null ? payloadJson : "{}");
        e.setStatus(STATUS_PENDING);
        return outboxRepo.save(e);
    }

    @Scheduled(fixedDelayString = "${agent.outbox.poll-interval-ms:2000}")
    @Transactional
    public void publishPending() {
        if (!ensureEtcdConnected()) {
            return;
        }
        List<OutboxEventEntity> batch = outboxRepo.lockPending(50);
        for (OutboxEventEntity ev : batch) {
            try {
                applyToEtcd(ev);
                ev.setStatus(STATUS_PUBLISHED);
                ev.setPublishedAt(Instant.now());
                outboxRepo.save(ev);
                log.info("outbox_published id={} type={} aggregate={}",
                        ev.getId(), ev.getEventType(), ev.getAggregateId());
            } catch (Exception ex) {
                log.warn("outbox_publish_failed id={} err={}", ev.getId(), ex.toString());
                // 保持 PENDING，下一轮重试（最终一致）
            }
        }
    }

    private void applyToEtcd(OutboxEventEntity ev) throws Exception {
        Map<String, Object> body = mapper.readValue(ev.getPayload(), MAP_TYPE);
        switch (ev.getEventType()) {
            case EVENT_TOOL_DELETE -> etcdKv.delete(ByteSequence.from(ETCD_TOOL_PREFIX + payloadName(body, ev), StandardCharsets.UTF_8))
                    .get(ETCD_OP_TIMEOUT_SECONDS, TimeUnit.SECONDS);
            case EVENT_TOOL_UPSERT -> putEtcd(ETCD_TOOL_PREFIX, requireName(body, "TOOL_UPSERT"), ev.getPayload());
            case EVENT_MCP_DELETE -> etcdKv.delete(ByteSequence.from(ETCD_MCP_PREFIX + payloadName(body, ev), StandardCharsets.UTF_8))
                    .get(ETCD_OP_TIMEOUT_SECONDS, TimeUnit.SECONDS);
            case EVENT_MCP_UPSERT -> putEtcd(ETCD_MCP_PREFIX, requireName(body, "MCP_UPSERT"), ev.getPayload());
            default -> throw new IllegalArgumentException("unsupported outbox event_type: " + ev.getEventType());
        }
    }

    private void putEtcd(String prefix, String name, String payload) throws Exception {
        etcdKv.put(
                ByteSequence.from(prefix + name, StandardCharsets.UTF_8),
                ByteSequence.from(payload, StandardCharsets.UTF_8)
        ).get(ETCD_OP_TIMEOUT_SECONDS, TimeUnit.SECONDS);
    }

    private static String payloadName(Map<String, Object> body, OutboxEventEntity ev) {
        return String.valueOf(body.getOrDefault("name", ev.getAggregateId()));
    }

    private static String requireName(Map<String, Object> body, String eventType) {
        Object nameObj = body.get("name");
        if (nameObj == null || String.valueOf(nameObj).isBlank()) {
            throw new IllegalArgumentException(eventType + " payload missing name");
        }
        return String.valueOf(nameObj);
    }

    public long pendingCount() {
        return outboxRepo.countByStatus(STATUS_PENDING);
    }
}
