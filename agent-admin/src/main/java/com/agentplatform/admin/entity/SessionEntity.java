package com.agentplatform.admin.entity;

import jakarta.persistence.*;
import java.time.Instant;

@Entity
@Table(name = "sessions")
public class SessionEntity {
    @Id
    @Column(length = 64)
    private String id;

    @Column(name = "agent_id", nullable = false)
    private Long agentId;

    @Column(name = "agent_version", nullable = false)
    private Integer agentVersion;

    @Column(name = "user_id", nullable = false, length = 64)
    private String userId = "anonymous";

    @Column(nullable = false, length = 16)
    private String status = "active";

    @Column(name = "created_at", nullable = false, updatable = false)
    private Instant createdAt = Instant.now();

    public String getId() { return id; }
    public void setId(String id) { this.id = id; }
    public Long getAgentId() { return agentId; }
    public void setAgentId(Long agentId) { this.agentId = agentId; }
    public Integer getAgentVersion() { return agentVersion; }
    public void setAgentVersion(Integer agentVersion) { this.agentVersion = agentVersion; }
    public String getUserId() { return userId; }
    public void setUserId(String userId) { this.userId = userId; }
    public String getStatus() { return status; }
    public void setStatus(String status) { this.status = status; }
    public Instant getCreatedAt() { return createdAt; }
    public void setCreatedAt(Instant createdAt) { this.createdAt = createdAt; }
}
