package com.agentplatform.admin.entity;

import jakarta.persistence.*;
import org.hibernate.annotations.JdbcTypeCode;
import org.hibernate.type.SqlTypes;

import java.time.Instant;

@Entity
@Table(name = "mcp_servers")
public class McpServerEntity {
    @Id
    @GeneratedValue(strategy = GenerationType.IDENTITY)
    private Long id;

    @Column(nullable = false, unique = true, length = 128)
    private String name;

    /** stdio | streamable_http（sse 为遗留，Engine 拒绝作为主路径） */
    @Column(nullable = false, length = 16)
    private String transport;

    /** stdio: 命令路径；streamable_http: URL */
    @Column(nullable = false, length = 512)
    private String endpoint;

    /**
     * 运行时与鉴权配置（非明文密钥）。示例：
     * {"args":["-mode","stdio"],"env":[],"supervise":true,"disable_standalone_sse":true,"auth_secret_ref":"env:X"}
     */
    @JdbcTypeCode(SqlTypes.JSON)
    @Column(name = "auth_config", nullable = false, columnDefinition = "jsonb")
    private String authConfig = "{}";

    /** inactive | active | failed */
    @Column(nullable = false, length = 16)
    private String status = "inactive";

    @Column(name = "created_at", nullable = false, updatable = false)
    private Instant createdAt = Instant.now();

    public Long getId() { return id; }
    public void setId(Long id) { this.id = id; }
    public String getName() { return name; }
    public void setName(String name) { this.name = name; }
    public String getTransport() { return transport; }
    public void setTransport(String transport) { this.transport = transport; }
    public String getEndpoint() { return endpoint; }
    public void setEndpoint(String endpoint) { this.endpoint = endpoint; }
    public String getAuthConfig() { return authConfig; }
    public void setAuthConfig(String authConfig) { this.authConfig = authConfig; }
    public String getStatus() { return status; }
    public void setStatus(String status) { this.status = status; }
    public Instant getCreatedAt() { return createdAt; }
    public void setCreatedAt(Instant createdAt) { this.createdAt = createdAt; }
}
