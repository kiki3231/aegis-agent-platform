package com.agentplatform.admin.entity;

import jakarta.persistence.*;
import org.hibernate.annotations.JdbcTypeCode;
import org.hibernate.type.SqlTypes;

import java.time.Instant;

@Entity
@Table(name = "agent_versions")
public class AgentVersionEntity {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private Long id;

    @Column(name = "agent_id", nullable = false)
    private Long agentId;

    @Column(nullable = false)
    private Integer version;

    @Column(name = "system_prompt", nullable = false, columnDefinition = "text")
    private String systemPrompt = "";

    @Column(nullable = false, length = 128)
    private String model;

    @Column(nullable = false)
    private Double temperature = 0.7;

    @JdbcTypeCode(SqlTypes.ARRAY)
    @Column(name = "tool_ids", columnDefinition = "bigint[]")
    private Long[] toolIds = new Long[0];

    @JdbcTypeCode(SqlTypes.ARRAY)
    @Column(name = "kb_ids", columnDefinition = "bigint[]")
    private Long[] kbIds = new Long[0];

    @JdbcTypeCode(SqlTypes.ARRAY)
    @Column(name = "mcp_servers", columnDefinition = "text[]")
    private String[] mcpServers = new String[0];

    @JdbcTypeCode(SqlTypes.JSON)
    @Column(name = "workers", nullable = false, columnDefinition = "jsonb")
    private String workers = "[]";

    @Column(nullable = false, length = 16)
    private String mode = "single";

    @Column(name = "max_iterations", nullable = false)
    private Integer maxIterations = 10;

    @Column(nullable = false, length = 16)
    private String status = "draft";

    /** 发布时冻结的定义内容 SHA-256 十六进制指纹；draft 可为空 */
    @Column(name = "definition_hash", nullable = false, length = 64)
    private String definitionHash = "";

    @Column(name = "created_at", nullable = false, updatable = false)
    private Instant createdAt = Instant.now();

    public Long getId() { return id; }
    public void setId(Long id) { this.id = id; }
    public Long getAgentId() { return agentId; }
    public void setAgentId(Long agentId) { this.agentId = agentId; }
    public Integer getVersion() { return version; }
    public void setVersion(Integer version) { this.version = version; }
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
    public String getWorkers() { return workers; }
    public void setWorkers(String workers) { this.workers = workers; }
    public String getMode() { return mode; }
    public void setMode(String mode) { this.mode = mode; }
    public Integer getMaxIterations() { return maxIterations; }
    public void setMaxIterations(Integer maxIterations) { this.maxIterations = maxIterations; }
    public String getStatus() { return status; }
    public void setStatus(String status) { this.status = status; }
    public String getDefinitionHash() { return definitionHash; }
    public void setDefinitionHash(String definitionHash) { this.definitionHash = definitionHash; }
    public Instant getCreatedAt() { return createdAt; }
    public void setCreatedAt(Instant createdAt) { this.createdAt = createdAt; }
}
