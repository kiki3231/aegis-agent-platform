package com.agentplatform.admin.service.kb;

/**
 * 投递 Kafka {@code doc.ingest}（at-least-once）。实现不得吞掉发送失败。
 */
public interface DocIngestPublisher {
    void publish(String documentKey, String payloadJson);
}
