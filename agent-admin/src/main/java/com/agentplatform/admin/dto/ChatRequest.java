package com.agentplatform.admin.dto;

public class ChatRequest {
    private Long agentId;
    private String sessionId;
    private String message;
    private String userId;
    /** 客户端幂等键；空则由服务端生成 */
    private String requestId;
    /** 续传时携带已有 runId */
    private String runId;
    /** Last-Event-ID / 续传起点；只返回 event_seq 更大的事件 */
    private Long resumeFromSeq;

    public Long getAgentId() { return agentId; }
    public void setAgentId(Long agentId) { this.agentId = agentId; }
    public String getSessionId() { return sessionId; }
    public void setSessionId(String sessionId) { this.sessionId = sessionId; }
    public String getMessage() { return message; }
    public void setMessage(String message) { this.message = message; }
    public String getUserId() { return userId; }
    public void setUserId(String userId) { this.userId = userId; }
    public String getRequestId() { return requestId; }
    public void setRequestId(String requestId) { this.requestId = requestId; }
    public String getRunId() { return runId; }
    public void setRunId(String runId) { this.runId = runId; }
    public Long getResumeFromSeq() { return resumeFromSeq; }
    public void setResumeFromSeq(Long resumeFromSeq) { this.resumeFromSeq = resumeFromSeq; }
}
