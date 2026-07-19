package com.agentplatform.admin.service;

import com.agentplatform.admin.entity.OutboxEventEntity;
import com.agentplatform.admin.repository.OutboxEventRepository;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.ArgumentCaptor;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.Mockito.*;

@ExtendWith(MockitoExtension.class)
class OutboxPublisherTest {

    @Mock
    OutboxEventRepository outboxRepo;

    @Test
    void enqueuePersistsPendingEvent() {
        OutboxPublisher p = new OutboxPublisher(outboxRepo, new ObjectMapper(), "http://localhost:2379");
        when(outboxRepo.save(any(OutboxEventEntity.class))).thenAnswer(inv -> {
            OutboxEventEntity e = inv.getArgument(0);
            e.setId(1L);
            return e;
        });

        OutboxEventEntity saved = p.enqueue(
                OutboxPublisher.AGGREGATE_TOOL,
                "42",
                OutboxPublisher.EVENT_TOOL_UPSERT,
                "{\"name\":\"demo\"}"
        );

        ArgumentCaptor<OutboxEventEntity> cap = ArgumentCaptor.forClass(OutboxEventEntity.class);
        verify(outboxRepo).save(cap.capture());
        assertEquals(OutboxPublisher.STATUS_PENDING, cap.getValue().getStatus());
        assertEquals(OutboxPublisher.EVENT_TOOL_UPSERT, cap.getValue().getEventType());
        assertEquals("42", cap.getValue().getAggregateId());
        assertEquals(1L, saved.getId());
    }

    @Test
    void publishPendingNoopsWhenEtcdUnavailable() {
        OutboxPublisher p = new OutboxPublisher(outboxRepo, new ObjectMapper(), "http://localhost:2379");
        p.publishPending();
        verify(outboxRepo, never()).lockPending(anyInt());
    }
}
