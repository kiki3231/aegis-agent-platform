package com.agentplatform.admin.dto;

public class CreateAgentRequest {
    private String name;
    private String systemPrompt;
    private String model;
    private Double temperature;
    private Long[] toolIds;
    private Long[] kbIds;
    private String[] mcpServers;
    private String mode;
    private Integer maxIterations;
    private WorkerRefRequest[] workers;

    public String getName() { return name; }
    public void setName(String name) { this.name = name; }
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
    public WorkerRefRequest[] getWorkers() { return workers; }
    public void setWorkers(WorkerRefRequest[] workers) { this.workers = workers; }
}

