package com.agentplatform.admin.dto;

public class CreateKnowledgeBaseRequest {
    private String name;
    private String embedModel;

    public String getName() { return name; }
    public void setName(String name) { this.name = name; }
    public String getEmbedModel() { return embedModel; }
    public void setEmbedModel(String embedModel) { this.embedModel = embedModel; }
}
