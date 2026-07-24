package com.agentplatform.admin.dto;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;

/**
 * Supervisor 模式下的 Worker 引用。
 * 发布时若仅填 agentId，会解析并冻结对方已发布定义快照到 definition。
 */
@JsonIgnoreProperties(ignoreUnknown = true)
public class WorkerRefRequest {
    @JsonProperty("agent_id")
    private String agentId;
    @JsonProperty("agent_version")
    private Integer agentVersion;
    private String name;
    private String description;
    /** 内嵌定义快照；可与 agentId 二选一或并存（发布时以解析结果为准） */
    private NestedAgentDefinition definition;

    public String getAgentId() { return agentId; }
    public void setAgentId(String agentId) { this.agentId = agentId; }
    public Integer getAgentVersion() { return agentVersion; }
    public void setAgentVersion(Integer agentVersion) { this.agentVersion = agentVersion; }
    public String getName() { return name; }
    public void setName(String name) { this.name = name; }
    public String getDescription() { return description; }
    public void setDescription(String description) { this.description = description; }
    public NestedAgentDefinition getDefinition() { return definition; }
    public void setDefinition(NestedAgentDefinition definition) { this.definition = definition; }

    @JsonIgnoreProperties(ignoreUnknown = true)
    public static class NestedAgentDefinition {
        @JsonProperty("system_prompt")
        private String systemPrompt;
        private String model;
        private Double temperature;
        @JsonProperty("tool_ids")
        private Long[] toolIds;
        @JsonProperty("kb_ids")
        private Long[] kbIds;
        @JsonProperty("mcp_servers")
        private String[] mcpServers;
        private String mode;
        @JsonProperty("max_iterations")
        private Integer maxIterations;

        public String getSystemPrompt() { return systemPrompt; }
        public void setSystemPrompt(String systemPrompt) { this.systemPrompt = systemPrompt; }
        public String getModel() { return model; }
        public void setModel(String model) { this.model = model; }
        public Double getTemperature() { return temperature; }
        public void setTemperature(Double temperature) { this.temperature = temperature; }
        public Long[] getToolIds() { return toolIds; }
        public void setToolIds(Long[] toolIds) { this.toolIds = toolIds; }
        public Long[] getKbIds() { return kbIds; }
        public void setKbIds(Long[] kbIds) { this.kbIds = kbIds; }
        public String[] getMcpServers() { return mcpServers; }
        public void setMcpServers(String[] mcpServers) { this.mcpServers = mcpServers; }
        public String getMode() { return mode; }
        public void setMode(String mode) { this.mode = mode; }
        public Integer getMaxIterations() { return maxIterations; }
        public void setMaxIterations(Integer maxIterations) { this.maxIterations = maxIterations; }
    }
}
