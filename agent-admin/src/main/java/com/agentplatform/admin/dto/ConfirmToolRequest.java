package com.agentplatform.admin.dto;

public class ConfirmToolRequest {
    private String sessionId;
    private String callId;
    private boolean approved;
    private String reason;

    public String getSessionId() { return sessionId; }
    public void setSessionId(String sessionId) { this.sessionId = sessionId; }
    public String getCallId() { return callId; }
    public void setCallId(String callId) { this.callId = callId; }
    public boolean isApproved() { return approved; }
    public void setApproved(boolean approved) { this.approved = approved; }
    public String getReason() { return reason; }
    public void setReason(String reason) { this.reason = reason; }
}
