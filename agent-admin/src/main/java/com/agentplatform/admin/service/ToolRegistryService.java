package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.RegisterToolRequest;
import com.agentplatform.admin.dto.RequestValidation;
import com.agentplatform.admin.entity.ToolEntity;
import com.agentplatform.admin.repository.ToolRepository;
import com.agentplatform.admin.security.SecretRefs;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * 工具注册：PostgreSQL 为权威源；etcd 经事务 Outbox 异步同步（DB 成功、etcd 失败仍最终一致）。
 */
@Service
public class ToolRegistryService {

    private static final Logger log = LoggerFactory.getLogger(ToolRegistryService.class);

    private final ToolRepository toolRepo;
    private final OutboxPublisher outboxPublisher;
    private final ObjectMapper mapper;

    public ToolRegistryService(ToolRepository toolRepo,
                               OutboxPublisher outboxPublisher,
                               ObjectMapper mapper) {
        this.toolRepo = toolRepo;
        this.outboxPublisher = outboxPublisher;
        this.mapper = mapper;
    }

    public List<ToolEntity> list() {
        return toolRepo.findAll();
    }

    @Transactional
    public ToolEntity register(RegisterToolRequest req) {
        RequestValidation.requireText(req.getName(), "name", 128);
        RequestValidation.maxLength(req.getEndpoint(), "endpoint", 512);
        RequestValidation.maxLength(req.getIdempotencyKey(), "idempotencyKey", 256);
        RequestValidation.maxLength(req.getAuthSecretRef() == null ? null : req.getAuthSecretRef().trim(), "authSecretRef", 256);
        String type = req.getType() == null ? "http" : req.getType();
        if (!(type.equals("http") || type.equals("builtin") || type.equals("mcp"))) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "type 仅支持 http|builtin|mcp");
        }
        if (type.equals("http")) RequestValidation.requireText(req.getEndpoint(), "endpoint", 512);
        if (toolRepo.findByName(req.getName()).isPresent()) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "工具名已存在");
        }
        ToolEntity t = new ToolEntity();
        t.setName(req.getName());
        t.setDescription(req.getDescription() != null ? req.getDescription() : "");
        t.setType(type);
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
        try {
            SecretRefs.validateOrThrow(req.getAuthSecretRef());
        } catch (IllegalArgumentException e) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, e.getMessage());
        }
        if (SecretRefs.looksLikePlainSecret(req.getAuthSecretRef())) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "禁止将明文密钥写入 authSecretRef");
        }
        t.setAuthSecretRef(req.getAuthSecretRef() == null || req.getAuthSecretRef().isBlank()
                ? null : req.getAuthSecretRef().trim());
        toolRepo.save(t);

        try {
            String payload = buildToolPayload(t);
            outboxPublisher.enqueue(
                    OutboxPublisher.AGGREGATE_TOOL,
                    String.valueOf(t.getId()),
                    OutboxPublisher.EVENT_TOOL_UPSERT,
                    payload
            );
            log.info("tool_registered_outbox name={} id={}", t.getName(), t.getId());
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.INTERNAL_SERVER_ERROR, "outbox 入队失败: " + e.getMessage());
        }
        return t;
    }

    private String buildToolPayload(ToolEntity t) throws Exception {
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
        // 仅同步引用字符串，永不写入解析后的明文
        payload.put("auth_secret_ref", t.getAuthSecretRef());
        return mapper.writeValueAsString(payload);
    }
}
