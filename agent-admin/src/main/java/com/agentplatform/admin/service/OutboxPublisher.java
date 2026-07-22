package com.agentplatform.admin.service;

import com.agentplatform.admin.entity.OutboxEventEntity;
import com.agentplatform.admin.repository.OutboxEventRepository;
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
    private Client etcdClient;
    private KV etcdKv;

    public OutboxPublisher(OutboxEventRepository outboxRepo,
                           ObjectMapper mapper,
                           @Value("${agent.etcd.endpoints:http://localhost:2379}") String etcdEndpoints) {
        this.outboxRepo = outboxRepo;
        this.mapper = mapper;
        this.etcdEndpoints = etcdEndpoints;
    }

    @PostConstruct
    void initEtcd() {
        try {
            etcdClient = Client.builder().endpoints(etcdEndpoints).build();
            etcdKv = etcdClient.getKVClient();
            log.info("outbox_etcd_connected endpoints={}", etcdEndpoints);
        } catch (Exception e) {
            log.warn("outbox_etcd_unavailable: {} — PENDING 事件将积压直至 etcd 恢复", e.getMessage());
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
        if (etcdKv == null) {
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

    @SuppressWarnings("unchecked")
    private void applyToEtcd(OutboxEventEntity ev) throws Exception {
        if (EVENT_TOOL_DELETE.equals(ev.getEventType())) {
            Map<String, Object> body = mapper.readValue(ev.getPayload(), Map.class);
            String name = String.valueOf(body.getOrDefault("name", ev.getAggregateId()));
            String key = ETCD_TOOL_PREFIX + name;
            etcdKv.delete(ByteSequence.from(key, StandardCharsets.UTF_8)).get();
            return;
        }
        if (EVENT_TOOL_UPSERT.equals(ev.getEventType())) {
            Map<String, Object> body = mapper.readValue(ev.getPayload(), Map.class);
            Object nameObj = body.get("name");
            if (nameObj == null || String.valueOf(nameObj).isBlank()) {
                throw new IllegalArgumentException("TOOL_UPSERT payload missing name");
            }
            String key = ETCD_TOOL_PREFIX + nameObj;
            etcdKv.put(
                    ByteSequence.from(key, StandardCharsets.UTF_8),
                    ByteSequence.from(ev.getPayload(), StandardCharsets.UTF_8)
            ).get();
            return;
        }
        if (EVENT_MCP_DELETE.equals(ev.getEventType())) {
            Map<String, Object> body = mapper.readValue(ev.getPayload(), Map.class);
            String name = String.valueOf(body.getOrDefault("name", ev.getAggregateId()));
            String key = ETCD_MCP_PREFIX + name;
            etcdKv.delete(ByteSequence.from(key, StandardCharsets.UTF_8)).get();
            return;
        }
        if (EVENT_MCP_UPSERT.equals(ev.getEventType())) {
            Map<String, Object> body = mapper.readValue(ev.getPayload(), Map.class);
            Object nameObj = body.get("name");
            if (nameObj == null || String.valueOf(nameObj).isBlank()) {
                throw new IllegalArgumentException("MCP_UPSERT payload missing name");
            }
            String key = ETCD_MCP_PREFIX + nameObj;
            etcdKv.put(
                    ByteSequence.from(key, StandardCharsets.UTF_8),
                    ByteSequence.from(ev.getPayload(), StandardCharsets.UTF_8)
            ).get();
            return;
        }
        throw new IllegalArgumentException("unsupported outbox event_type: " + ev.getEventType());
    }

    public long pendingCount() {
        return outboxRepo.countByStatus(STATUS_PENDING);
    }
}
