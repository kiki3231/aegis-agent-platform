package com.agentplatform.admin.service;

import com.agentplatform.admin.dto.WorkerRefRequest;
import com.agentplatform.admin.entity.AgentVersionEntity;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.node.ArrayNode;
import com.fasterxml.jackson.databind.node.ObjectNode;
import org.springframework.http.HttpStatus;
import org.springframework.web.server.ResponseStatusException;

/**
 * Supervisor workers JSON 规范化与发布冻结（单层：Worker 定义中清空 workers、mode=single）。
 */
final class WorkerSnapshotSupport {

    private WorkerSnapshotSupport() {}

    static String toJson(ObjectMapper mapper, WorkerRefRequest[] workers) {
        if (workers == null) {
            return "[]";
        }
        try {
            ArrayNode arr = mapper.createArrayNode();
            for (WorkerRefRequest w : workers) {
                if (w == null) {
                    continue;
                }
                arr.add(toNode(mapper, w));
            }
            return mapper.writeValueAsString(arr);
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "workers 序列化失败", e);
        }
    }

    /**
     * 发布时冻结：保证每项有 name + definition 快照；禁止嵌套 workers；mode 强制 single。
     * 若仅有 agentId，由 caller 注入已解析的 definition 后再调用，或在此之前完成解析。
     */
    static String freeze(ObjectMapper mapper, String workersJson) {
        try {
            JsonNode root = mapper.readTree(workersJson == null || workersJson.isBlank() ? "[]" : workersJson);
            if (!root.isArray()) {
                throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "workers 必须是 JSON 数组");
            }
            ArrayNode out = mapper.createArrayNode();
            for (JsonNode item : root) {
                if (item == null || item.isNull()) {
                    continue;
                }
                ObjectNode w = mapper.createObjectNode();
                String name = text(item, "name");
                if (name == null || name.isBlank()) {
                    throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "worker.name 必填");
                }
                w.put("name", name.trim());
                String desc = text(item, "description");
                if (desc != null) {
                    w.put("description", desc);
                }
                String agentId = text(item, "agent_id");
                if (agentId == null) {
                    agentId = text(item, "agentId");
                }
                if (agentId != null && !agentId.isBlank()) {
                    w.put("agent_id", agentId);
                }
                int ver = intVal(item, "agent_version", intVal(item, "agentVersion", 0));
                if (ver > 0) {
                    w.put("agent_version", ver);
                }
                JsonNode def = item.get("definition");
                if (def == null || def.isNull() || !def.isObject()) {
                    throw new ResponseStatusException(HttpStatus.BAD_REQUEST,
                            "worker '" + name + "' 缺少 definition 快照（发布前须冻结）");
                }
                w.set("definition", sanitizeDefinition(mapper, def));
                out.add(w);
            }
            return mapper.writeValueAsString(out);
        } catch (ResponseStatusException e) {
            throw e;
        } catch (Exception e) {
            throw new ResponseStatusException(HttpStatus.BAD_REQUEST, "workers 冻结失败: " + e.getMessage(), e);
        }
    }

    static ObjectNode sanitizeDefinition(ObjectMapper mapper, JsonNode def) {
        ObjectNode n = mapper.createObjectNode();
        n.put("system_prompt", textOr(def, "system_prompt", textOr(def, "systemPrompt", "")));
        n.put("model", textOr(def, "model", ""));
        n.put("temperature", doubleVal(def, "temperature", 0.7));
        n.set("tool_ids", arrayOrEmpty(mapper, first(def, "tool_ids", "toolIds")));
        n.set("kb_ids", arrayOrEmpty(mapper, first(def, "kb_ids", "kbIds")));
        n.set("mcp_servers", arrayOrEmpty(mapper, first(def, "mcp_servers", "mcpServers")));
        // 单层委派：Worker 禁止再挂 workers，且 mode 强制 single
        n.put("mode", "single");
        n.put("max_iterations", intVal(def, "max_iterations", intVal(def, "maxIterations", 10)));
        n.set("workers", mapper.createArrayNode());
        return n;
    }

    static ObjectNode definitionFromVersion(ObjectMapper mapper, AgentVersionEntity v) {
        ObjectNode n = mapper.createObjectNode();
        n.put("system_prompt", v.getSystemPrompt() == null ? "" : v.getSystemPrompt());
        n.put("model", v.getModel() == null ? "" : v.getModel());
        n.put("temperature", v.getTemperature() == null ? 0.7 : v.getTemperature());
        n.set("tool_ids", mapper.valueToTree(v.getToolIds() == null ? new Long[0] : v.getToolIds()));
        n.set("kb_ids", mapper.valueToTree(v.getKbIds() == null ? new Long[0] : v.getKbIds()));
        n.set("mcp_servers", mapper.valueToTree(v.getMcpServers() == null ? new String[0] : v.getMcpServers()));
        n.put("mode", "single");
        n.put("max_iterations", v.getMaxIterations() == null ? 10 : v.getMaxIterations());
        n.set("workers", mapper.createArrayNode());
        return n;
    }

    private static ObjectNode toNode(ObjectMapper mapper, WorkerRefRequest w) {
        ObjectNode n = mapper.createObjectNode();
        if (w.getAgentId() != null) {
            n.put("agent_id", w.getAgentId());
        }
        if (w.getAgentVersion() != null) {
            n.put("agent_version", w.getAgentVersion());
        }
        if (w.getName() != null) {
            n.put("name", w.getName());
        }
        if (w.getDescription() != null) {
            n.put("description", w.getDescription());
        }
        if (w.getDefinition() != null) {
            WorkerRefRequest.NestedAgentDefinition d = w.getDefinition();
            ObjectNode def = mapper.createObjectNode();
            def.put("system_prompt", d.getSystemPrompt() == null ? "" : d.getSystemPrompt());
            def.put("model", d.getModel() == null ? "" : d.getModel());
            def.put("temperature", d.getTemperature() == null ? 0.7 : d.getTemperature());
            def.set("tool_ids", mapper.valueToTree(d.getToolIds() == null ? new Long[0] : d.getToolIds()));
            def.set("kb_ids", mapper.valueToTree(d.getKbIds() == null ? new Long[0] : d.getKbIds()));
            def.set("mcp_servers", mapper.valueToTree(d.getMcpServers() == null ? new String[0] : d.getMcpServers()));
            def.put("mode", "single");
            def.put("max_iterations", d.getMaxIterations() == null ? 10 : d.getMaxIterations());
            def.set("workers", mapper.createArrayNode());
            n.set("definition", def);
        }
        return n;
    }

    private static JsonNode first(JsonNode n, String a, String b) {
        JsonNode x = n.get(a);
        if (x != null && !x.isNull()) {
            return x;
        }
        return n.get(b);
    }

    private static ArrayNode arrayOrEmpty(ObjectMapper mapper, JsonNode n) {
        if (n != null && n.isArray()) {
            return (ArrayNode) n;
        }
        return mapper.createArrayNode();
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
}
