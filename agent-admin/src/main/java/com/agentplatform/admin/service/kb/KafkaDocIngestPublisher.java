package com.agentplatform.admin.service.kb;

import org.apache.kafka.clients.producer.KafkaProducer;
import org.apache.kafka.clients.producer.Producer;
import org.apache.kafka.clients.producer.ProducerConfig;
import org.apache.kafka.clients.producer.ProducerRecord;
import org.apache.kafka.common.serialization.StringSerializer;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.DisposableBean;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Component;

import java.time.Duration;
import java.util.Properties;
import java.util.concurrent.TimeUnit;

@Component
public class KafkaDocIngestPublisher implements DocIngestPublisher, DisposableBean {

    private static final Logger log = LoggerFactory.getLogger(KafkaDocIngestPublisher.class);

    private final Producer<String, String> producer;
    private final String topic;
    private final long sendTimeoutSeconds;

    public KafkaDocIngestPublisher(
            @Value("${agent.kafka.brokers:localhost:9094}") String brokers,
            @Value("${agent.kafka.topic-doc-ingest:doc.ingest}") String topic,
            @Value("${agent.kafka.send-timeout-seconds:10}") long sendTimeoutSeconds) {
        this.topic = topic;
        this.sendTimeoutSeconds = sendTimeoutSeconds > 0 ? sendTimeoutSeconds : 10;
        Properties props = new Properties();
        props.put(ProducerConfig.BOOTSTRAP_SERVERS_CONFIG, brokers);
        props.put(ProducerConfig.KEY_SERIALIZER_CLASS_CONFIG, StringSerializer.class.getName());
        props.put(ProducerConfig.VALUE_SERIALIZER_CLASS_CONFIG, StringSerializer.class.getName());
        props.put(ProducerConfig.ACKS_CONFIG, "all");
        props.put(ProducerConfig.CLIENT_ID_CONFIG, "agent-admin-doc-ingest");
        props.put(ProducerConfig.MAX_BLOCK_MS_CONFIG, Math.min(this.sendTimeoutSeconds * 1000, 15_000));
        this.producer = new KafkaProducer<>(props);
        log.info("kafka_doc_ingest_producer brokers={} topic={}", brokers, topic);
    }

    @Override
    public void publish(String documentKey, String payloadJson) {
        try {
            producer.send(new ProducerRecord<>(topic, documentKey, payloadJson))
                    .get(sendTimeoutSeconds, TimeUnit.SECONDS);
        } catch (Exception e) {
            throw new IllegalStateException("publish doc.ingest failed: " + e.getMessage(), e);
        }
    }

    @Override
    public void destroy() {
        producer.close(Duration.ofSeconds(5));
    }
}
