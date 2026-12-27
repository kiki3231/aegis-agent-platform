package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.CreateAgentRequest;
import com.agentplatform.admin.dto.UpdateAgentRequest;
import com.agentplatform.admin.dto.RequestValidation;
import com.agentplatform.admin.entity.AgentEntity;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.agentplatform.admin.repository.AgentRepository;
import com.agentplatform.admin.repository.AgentVersionRepository;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import org.springframework.http.HttpStatus;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.server.ResponseStatusException;

import java.security.MessageDigest;
import java.util.HexFormat;
import java.util.List;

@Service
public class AgentService {

    private final AgentRepository agentRepo;
    private final AgentVersionRepository versionRepo;
    private final ObjectMapper mapper;

    public AgentService(AgentRepository agentRepo, AgentVersionRepository versionRepo, ObjectMapper mapper) {
        this.agentRepo = agentRepo;
        this.versionRepo = versionRepo;
        this.mapper = mapper;
    }

    public List<AgentEntity> listAgents() {
        return agentRepo.findAll();
    }

    public AgentEntity getAgent(Long id) {
        return agentRepo.findById(id)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "Agent 不存在"));
    }

    @Transactional
    public AgentEntity createAgent(CreateAgentRequest req) {
        RequestValidation.requireText(req.getName(), "name", 128);
        RequestValidation.maxLength(req.getModel(), "model", 128);
        RequestValidation.maxLength(req.getMode(), "mode", 16);
        if (agentRepo.findByName(req.getName()).isPresent()) {
            throw new ResponseStatusException(HttpStatus.CONFLICT, "Agent 名称已存在");
        }
        AgentEntity agent = new AgentEntity();
        agent.setName(req.getName());
        agentRepo.save(agent);

        AgentVersionEntity v = newVersionFromCreate(agent.getId(), 1, req);
        versionRepo.save(v);
        return agent;
    }

    @Transactional
    public AgentVersionEntity createVersion(Long agentId, UpdateAgentRequest req) {
        RequestValidation.maxLength(req.getModel(), "model", 128);
        RequestValidation.maxLength(req.getMode(), "mode", 16);
        lockAgent(agentId);
        AgentVersionEntity latest = versionRepo.findTopByAgentIdOrderByVersionDesc(agentId)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "无版本记录"));
        AgentVersionEntity v = copyFromLatest(latest, latest.getVersion() + 1, req);
        return versionRepo.save(v);
    }

    @Transactional
    public AgentVersionEntity publish(Long agentId, Integer version) {
        lockAgent(agentId);
        AgentVersionEntity target = versionRepo.findByAgentIdAndVersion(agentId, version)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "版本不存在"));

        // 发布前冻结 Worker 定义快照（解析 agent_id 引用、禁止嵌套委派）
        target.setWorkers(resolveAndFreezeWorkers(target.getWorkers()));

        versionRepo.findByAgentIdAndStatus(agentId, "published").ifPresent(p -> {
            p.setStatus("archived");
            versionRepo.save(p);
        });
        target.setDefinitionHash(computeDefinitionHash(target));
        target.setStatus("published");
        return versionRepo.save(target);
    }

    public AgentVersionEntity getPublishedVersion(Long agentId) {
        return versionRepo.findByAgentIdAndStatus(agentId, "published")
                .or(() -> versionRepo.findTopByAgentIdOrderByVersionDesc(agentId))
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "无可用版本"));
    }

    public List<AgentVersionEntity> listVersions(Long agentId) {
        getAgent(agentId);
        return versionRepo.findByAgentIdOrderByVersionDesc(agentId);
    }

    private void lockAgent(Long agentId) {
        agentRepo.findByIdForUpdate(agentId)
                .orElseThrow(() -> new ResponseStatusException(HttpStatus.NOT_FOUND, "Agent 不存在"));
    }

    private AgentVersionEntity newVersionFromCreate(Long agentId, int version, CreateAgentRequest req) {
        AgentVersionEntity v = new AgentVersionEntity();
        v.setAgentId(agentId);
        v.setVersion(version);
        v.setSystemPrompt(req.getSystemPrompt() != null ? req.getSystemPrompt() : "");
        v.setModel(req.getModel() != null ? req.getModel() : "deepseek-chat");
        v.setTemperature(req.getTemperature() != null ? req.getTemperature() : 0.7);
        v.setToolIds(req.getToolIds() != null ? req.getToolIds() : new Long[]{1L, 2L});
        v.setKbIds(req.getKbIds() != null ? req.getKbIds() : new Long[0]);
        v.setMcpServers(req.getMcpServers() != null ? req.getMcpServers() : new String[0]);
        v.setMode(req.getMode() != null ? req.getMode() : "single");
        v.setMaxIterations(req.getMaxIterations() != null ? req.getMaxIterations() : 10);
        v.setWorkers(WorkerSnapshotSupport.toJson(mapper, req.getWorkers()));
        v.setStatus("draft");
        return v;
    }

    private AgentVersionEntity copyFromLatest(AgentVersionEntity latest, int version, UpdateAgentRequest req) {
        AgentVersionEntity v = new AgentVersionEntity();
        v.setAgentId(latest.getAgentId());
        v.setVersion(version);
        v.setSystemPrompt(req.getSystemPrompt() != null ? req.getSystemPrompt() : latest.getSystemPrompt());
        v.setModel(req.getModel() != null ? req.getModel() : latest.getModel());
        v.setTemperature(req.getTemperature() != null ? req.getTemperature() : latest.getTemperature());
        v.setToolIds(req.getToolIds() != null ? req.getToolIds() : latest.getToolIds());
        v.setKbIds(req.getKbIds() != null ? req.getKbIds() : latest.getKbIds());
        v.setMcpServers(req.getMcpServers() != null ? req.getMcpServers() : latest.getMcpServers());
        v.setMode(req.getMode() != null ? req.getMode() : latest.getMode());
        v.setMaxIterations(req.getMaxIterations() != null ? req.getMaxIterations() : latest.getMaxIterations());
        if (req.getWorkers() != null) {
            v.setWorkers(WorkerSnapshotSupport.toJson(mapper, req.getWorkers()));
        } else {
            v.setWorkers(latest.getWorkers());
        }
        v.setStatus("draft");
        return v;
    }

    /**
     * 解析 workers 中的 agent_id 引用，嵌入已发布（或指定版本）定义，并规范化为单层快照。
     */
    String resolveAndFreezeWorkers(String workersJson) {
        try {
            JsonNode root = mapper.readTree(workersJson == null || workersJson.isBlank() ? "[]" : workersJson);
            if (!root.isArray()) {
                throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "workers 必须是 JSON 数组");
            }
            ArrayNode enriched = mapper.createArrayNode();
            for (JsonNode item : root) {
                if (item == null || item.isNull()) {
                    continue;
                }
                ObjectNode copy = item.deepCopy();
                JsonNode def = copy.get("definition");
                boolean hasDef = def != null && def.isObject();
                String agentId = text(copy, "agent_id");
                if (agentId == null) {
                    agentId = text(copy, "agentId");
                }
                if (!hasDef) {
                    if (agentId == null || agentId.isBlank()) {
                        throw new ResponseStatusException(HttpStatus.BAD_REQUEST,
                                "worker 需提供 definition 或可解析的 agent_id");
                    }
                    long id;
                    try {
                        id = Long.parseLong(agentId.trim());
                    } catch (NumberFormatException e) {
                        throw new ResponseStatusException(HttpStatus.BAD_REQUEST,
                                "worker.agent_id 非法: " + agentId);
                    }
                    int wantVer = intVal(copy, "agent_version", intVal(copy, "agentVersion", 0));
                    AgentVersionEntity snap;
                    if (wantVer > 0) {
                        snap = versionRepo.findByAgentIdAndVersion(id, wantVer)
                                .orElseThrow(() -> new ResponseStatusException(HttpStatus.BAD_REQUEST,
                                        "找不到 Worker Agent " + id + " 版本 " + wantVer));
                    } else {
                        snap = getPublishedVersion(id);
                    }
                    copy.put("agent_id", String.valueOf(id));
                    copy.put("agent_version", snap.getVersion());
                    if (!copy.hasNonNull("name") || copy.get("name").asText().isBlank()) {
                        AgentEntity ag = getAgent(id);
                        copy.put("name", ag.getName());
                    }
                    if (!copy.hasNonNull("description")) {
                        copy.put("description", "Worker: " + copy.get("name").asText());
                    }
                    copy.set("definition", WorkerSnapshotSupport.definitionFromVersion(mapper, snap));
                } else {
                    copy.set("definition", WorkerSnapshotSupport.sanitizeDefinition(mapper, def));
                    if (agentId != null && !agentId.isBlank()) {
                        copy.put("agent_id", agentId);
                    }
                }
                enriched.add(copy);
            }
            return WorkerSnapshotSupport.freeze(mapper, mapper.writeValueAsString(enriched));
        } catch (ResponseStatusException e) {
            throw e;
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "解析 workers 失败: " + e.getMessage(), e);
        }
    }

    /** 发布时冻结定义快照哈希，字段顺序固定以保证可复现。 */
    String computeDefinitionHash(AgentVersionEntity v) {
        try {
            ObjectNode n = mapper.createObjectNode();
            n.put("system_prompt", v.getSystemPrompt() == null ? "" : v.getSystemPrompt());
            n.put("model", v.getModel() == null ? "" : v.getModel());
            n.put("temperature", v.getTemperature() == null ? 0.7 : v.getTemperature());
            n.set("tool_ids", mapper.valueToTree(v.getToolIds() == null ? new Long[0] : v.getToolIds()));
            n.set("kb_ids", mapper.valueToTree(v.getKbIds() == null ? new Long[0] : v.getKbIds()));
            n.set("mcp_servers", mapper.valueToTree(v.getMcpServers() == null ? new String[0] : v.getMcpServers()));
            // workers 以规范化 JSON 文本参与哈希（与历史字段兼容）
            n.put("workers", v.getWorkers() == null ? "[]" : v.getWorkers());
            n.put("mode", v.getMode() == null ? "single" : v.getMode());
            n.put("max_iterations", v.getMaxIterations() == null ? 10 : v.getMaxIterations());
            byte[] raw = mapper.writeValueAsBytes(n);
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            return HexFormat.of().formatHex(md.digest(raw));
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.INTERNAL_SERVER_ERROR, "计算 definition_hash 失败", e);
        }
    }

    private static String text(JsonNode n, String field) {
        JsonNode v = n.get(field);
        return v == null || v.isNull() ? null : v.asText();
    }

    private static int intVal(JsonNode n, String field, int def) {
        JsonNode v = n.get(field);
        return v == null || v.isNull() || !v.isNumber() ? def : v.asInt();
    }
}
