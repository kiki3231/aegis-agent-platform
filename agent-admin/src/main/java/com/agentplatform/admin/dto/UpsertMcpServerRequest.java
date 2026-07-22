package com.agentplatform.admin.dto;

import java.util.List;
import java.util.Map;

public class UpsertMcpServerRequest {
    private String name;
    /** stdio | streamable_http */
    private String transport;
    private String endpoint;
    private String status; // active | inactive
    private List<String> args;
    private List<String> env;
    private String dir;
    private Boolean supervise;
    private Boolean disableStandaloneSse;
    private String authSecretRef;
    private Map<String, Object> authConfig;

    public String getName() { return name; }
    public void setName(String name) { this.name = name; }
    public String getTransport() { return transport; }
    public void setTransport(String transport) { this.transport = transport; }
    public String getEndpoint() { return endpoint; }
    public void setEndpoint(String endpoint) { this.endpoint = endpoint; }
    public String getStatus() { return status; }
    public void setStatus(String status) { this.status = status; }
    public List<String> getArgs() { return args; }
    public void setArgs(List<String> args) { this.args = args; }
    public List<String> getEnv() { return env; }
    public void setEnv(List<String> env) { this.env = env; }
    public String getDir() { return dir; }
    public void setDir(String dir) { this.dir = dir; }
    public Boolean getSupervise() { return supervise; }
    public void setSupervise(Boolean supervise) { this.supervise = supervise; }
    public Boolean getDisableStandaloneSse() { return disableStandaloneSse; }
    public void setDisableStandaloneSse(Boolean disableStandaloneSse) { this.disableStandaloneSse = disableStandaloneSse; }
    public String getAuthSecretRef() { return authSecretRef; }
    public void setAuthSecretRef(String authSecretRef) { this.authSecretRef = authSecretRef; }
    public Map<String, Object> getAuthConfig() { return authConfig; }
    public void setAuthConfig(Map<String, Object> authConfig) { this.authConfig = authConfig; }
}
