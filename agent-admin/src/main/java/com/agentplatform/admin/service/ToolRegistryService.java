package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.RegisterToolRequest;
import com.agentplatform.admin.entity.ToolEntity;
import com.agentplatform.admin.repository.ToolRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import io.etcd.jetcd.ByteSequence;
import io.etcd.jetcd.Client;
import io.etcd.jetcd.KV;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

import jakarta.annotation.PostConstruct;
import jakarta.annotation.PreDestroy;
import java.nio.charset.StandardCharsets;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

@Service
public class ToolRegistryService {

    private static final Logger log = LoggerFactory.getLogger(ToolRegistryService.class);
    private static final String ETCD_PREFIX = "/agent-platform/tools/";

    private final ToolRepository toolRepo;
    private final ObjectMapper mapper = new ObjectMapper();
    private final String etcdEndpoints;
    private Client etcdClient;
    private KV etcdKv;

    public ToolRegistryService(ToolRepository toolRepo,
                               @Value("${agent.etcd.endpoints:http://localhost:2379}") String etcdEndpoints) {
        this.toolRepo = toolRepo;
        this.etcdEndpoints = etcdEndpoints;
    }

    @PostConstruct
    void initEtcd() {
        try {
            etcdClient = Client.builder().endpoints(etcdEndpoints).build();
            etcdKv = etcdClient.getKVClient();
            log.info("etcd_client_connected endpoints={}", etcdEndpoints);
        } catch (Exception e) {
            log.warn("etcd_client_unavailable: {} — 工具仅落库，引擎侧动态发现需 etcd，见 tips/etcd-setup.md", e.getMessage());
        }
    }

    @PreDestroy
    void closeEtcd() {
        if (etcdClient != null) {
            etcdClient.close();
        }
    }

    public List<ToolEntity> list() {
        return toolRepo.findAll();
    }

    @Transactional
    public ToolEntity register(RegisterToolRequest req) {
        if (req.getName() == null || req.getName().isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "name 必填");
        }
        if (toolRepo.findByName(req.getName()).isPresent()) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "工具名已存在");
        }
        ToolEntity t = new ToolEntity();
        t.setName(req.getName());
        t.setDescription(req.getDescription() != null ? req.getDescription() : "");
        t.setType(req.getType() != null ? req.getType() : "http");
        try {
            t.setSchema(req.getSchema() != null ? mapper.writeValueAsString(req.getSchema()) : "{}");
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "schema 格式错误");
        }
        t.setEndpoint(req.getEndpoint());
        t.setTimeoutMs(req.getTimeoutMs() != null ? req.getTimeoutMs() : 10000);
        t.setRequiresConfirmation(Boolean.TRUE.equals(req.getRequiresConfirmation()));
        t.setIdempotencyKey(req.getIdempotencyKey());
        t.setReadOnly(req.getReadOnly() == null || req.getReadOnly());
        toolRepo.save(t);

        publishToEtcd(t);
        return t;
    }

    private void publishToEtcd(ToolEntity t) {
        if (etcdKv == null) {
            return;
        }
        try {
            Map<String, Object> payload = new HashMap<>();
            payload.put("id", t.getId());
            payload.put("name", t.getName());
            payload.put("description", t.getDescription());
            payload.put("type", t.getType());
            payload.put("schema", mapper.readTree(t.getSchema()));
            payload.put("endpoint", t.getEndpoint());
            payload.put("timeout_ms", t.getTimeoutMs());
            payload.put("requires_confirmation", t.getRequiresConfirmation());
            payload.put("idempotency_key", t.getIdempotencyKey());
            payload.put("read_only", t.getReadOnly());

            String key = ETCD_PREFIX + t.getName();
            String json = mapper.writeValueAsString(payload);
            etcdKv.put(
                    ByteSequence.from(key, StandardCharsets.UTF_8),
                    ByteSequence.from(json, StandardCharsets.UTF_8)
            ).get();
            log.info("tool_published_etcd name={}", t.getName());
        } catch (Exception e) {
            log.error("etcd_publish_failed name={}", t.getName(), e);
            // 不抛异常：DB 已落库，etcd 可后续补写
        }
    }
}
