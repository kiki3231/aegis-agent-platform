package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.UpsertMcpServerRequest;
import com.agentplatform.admin.dto.RequestValidation;
import com.agentplatform.admin.entity.McpServerEntity;
import com.agentplatform.admin.repository.McpServerRepository;
import com.agentplatform.admin.security.SecretRefs;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.HttpStatus;
import org.springframework.security.core.Authentication;
import org.springframework.security.core.context.SecurityContextHolder;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * MCP Server 注册：PostgreSQL 权威；etcd 经 Outbox 异步同步，Engine CatalogWatcher 动态 Attach/Detach。
 */
@Service
public class McpServerService {

    private static final Logger log = LoggerFactory.getLogger(McpServerService.class);

    private final McpServerRepository repo;
    private final OutboxPublisher outboxPublisher;
    private final ObjectMapper mapper;

    public McpServerService(McpServerRepository repo, OutboxPublisher outboxPublisher, ObjectMapper mapper) {
        this.repo = repo;
        this.outboxPublisher = outboxPublisher;
        this.mapper = mapper;
    }

    public List<McpServerEntity> list() {
        return repo.findAll();
    }

    @Transactional
    public McpServerEntity upsert(UpsertMcpServerRequest req) {
        validate(req);
        Map<String, Object> authCfg = buildAuthConfig(req);
        McpServerEntity e = repo.findByName(req.getName().trim()).orElseGet(McpServerEntity::new);
        boolean creating = e.getId() == null;
        e.setName(req.getName().trim());
        e.setTransport(normalizeTransport(req.getTransport()));
        e.setEndpoint(req.getEndpoint().trim());
        e.setStatus(normalizeStatus(req.getStatus()));
        e.setAuthConfig(writeJson(authCfg, "auth_config 格式错误"));
        repo.save(e);

        try {
            outboxPublisher.enqueue(
                    OutboxPublisher.AGGREGATE_MCP,
                    String.valueOf(e.getId()),
                    OutboxPublisher.EVENT_MCP_UPSERT,
                    buildEtcdPayload(e, authCfg)
            );
            log.info("mcp_server_upsert_outbox name={} id={} creating={}", e.getName(), e.getId(), creating);
        } catch (Exception ex) {
            throw new ResponseStatusException(HttpStatus.INTERNAL_SERVER_ERROR, "outbox 入队失败: " + ex.getMessage());
        }
        return e;
    }

    @Transactional
    public void delete(String name) {
        McpServerEntity e = repo.findByName(name)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "MCP Server 不存在"));
        try {
            Map<String, Object> payload = new HashMap<>();
            payload.put("name", e.getName());
            outboxPublisher.enqueue(
                    OutboxPublisher.AGGREGATE_MCP,
                    String.valueOf(e.getId()),
                    OutboxPublisher.EVENT_MCP_DELETE,
                    mapper.writeValueAsString(payload)
            );
        } catch (Exception ex) {
            throw new ResponseStatusException(HttpStatus.INTERNAL_SERVER_ERROR, "outbox 入队失败: " + ex.getMessage());
        }
        repo.delete(e);
        log.info("mcp_server_deleted_outbox name={}", name);
    }

    private void validate(UpsertMcpServerRequest req) {
        if (req.getName() == null || req.getName().isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "name 必填");
        }
        RequestValidation.maxLength(req.getName().trim(), "name", 128);
        if (req.getName().contains("__")) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "name 不能包含 __");
        }
        if (req.getTransport() == null || req.getTransport().isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "transport 必填");
        }
        String t = normalizeTransport(req.getTransport());
        if (!t.equals("stdio") && !t.equals("streamable_http") && !t.equals("sse")) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "transport 仅支持 stdio|streamable_http|sse");
        }
        // 安全防线：stdio 会在引擎宿主机直接拉起子进程，仅允许 ADMIN 注册，防止 DEVELOPER RCE
        if ("stdio".equals(t) && !currentUserHasRole("ROLE_ADMIN")) {
            throw new ResponseStatusException(HttpStatus.FORBIDDEN, "stdio MCP Server 会在引擎节点执行进程，仅允许 ADMIN 角色注册");
        }
        if (req.getEndpoint() == null || req.getEndpoint().isBlank()) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "endpoint 必填");
        }
        RequestValidation.maxLength(req.getEndpoint().trim(), "endpoint", 512);
        try {
            SecretRefs.validateOrThrow(req.getAuthSecretRef());
        } catch (IllegalArgumentException ex) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, ex.getMessage());
        }
        if (SecretRefs.looksLikePlainSecret(req.getAuthSecretRef())) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "禁止将明文密钥写入 authSecretRef");
        }
    }

    private static boolean currentUserHasRole(String role) {
        Authentication auth = SecurityContextHolder.getContext().getAuthentication();
        if (auth == null || auth.getAuthorities() == null) {
            return false;
        }
        return auth.getAuthorities().stream().anyMatch(a -> role.equals(a.getAuthority()));
    }

    private String normalizeTransport(String t) {
        String v = t.trim().toLowerCase(Locale.ROOT);
        if ("http".equals(v)) {
            return "streamable_http";
        }
        return v;
    }

    private String normalizeStatus(String s) {
        if (s == null || s.isBlank()) {
            return "inactive";
        }
        String v = s.trim().toLowerCase(Locale.ROOT);
        if (!v.equals("active") && !v.equals("inactive") && !v.equals("failed")) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "status 仅支持 active|inactive|failed");
        }
        return v;
    }

    private Map<String, Object> buildAuthConfig(UpsertMcpServerRequest req) {
        Map<String, Object> cfg = new HashMap<>();
        if (req.getAuthConfig() != null) {
            cfg.putAll(req.getAuthConfig());
        }
        if (req.getArgs() != null) {
            cfg.put("args", req.getArgs());
        }
        if (req.getEnv() != null) {
            cfg.put("env", req.getEnv());
        }
        if (req.getDir() != null) {
            cfg.put("dir", req.getDir());
        }
        if (req.getSupervise() != null) {
            cfg.put("supervise", req.getSupervise());
        }
        if (req.getDisableStandaloneSse() != null) {
            cfg.put("disable_standalone_sse", req.getDisableStandaloneSse());
        }
        if (req.getAuthSecretRef() != null && !req.getAuthSecretRef().isBlank()) {
            cfg.put("auth_secret_ref", req.getAuthSecretRef().trim());
        }
        Object secretRef = cfg.get("auth_secret_ref");
        if (secretRef != null) {
            if (!(secretRef instanceof String ref)) {
                throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "auth_secret_ref 必须是字符串引用");
            }
            try {
                SecretRefs.validateOrThrow(ref);
            } catch (IllegalArgumentException e) {
                throw new ResponseStatusException(HttpStatus.BAD_REQUEST, e.getMessage());
            }
            cfg.put("auth_secret_ref", ref.trim());
        }
        return cfg;
    }

    private String writeJson(Object value, String badRequestMsg) {
        try {
            return mapper.writeValueAsString(value);
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, badRequestMsg);
        }
    }

    private String buildEtcdPayload(McpServerEntity e, Map<String, Object> cfg) throws Exception {
        Map<String, Object> payload = new HashMap<>();
        payload.put("name", e.getName());
        payload.put("transport", e.getTransport());
        payload.put("endpoint", e.getEndpoint());
        payload.put("status", e.getStatus());
        if (cfg.get("args") instanceof List<?> args) {
            payload.put("args", args);
        }
        if (cfg.get("env") instanceof List<?> env) {
            payload.put("env", env);
        }
        if (cfg.get("dir") != null) {
            payload.put("dir", cfg.get("dir"));
        }
        if (cfg.get("supervise") instanceof Boolean b) {
            payload.put("supervise", b);
        }
        if (cfg.get("disable_standalone_sse") instanceof Boolean b) {
            payload.put("disable_standalone_sse", b);
        }
        payload.put("auth_config", cfg);
        return mapper.writeValueAsString(payload);
    }
}
