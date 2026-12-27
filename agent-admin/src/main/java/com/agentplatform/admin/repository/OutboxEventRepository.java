package com.agentplatform.admin.repository;

import com.agentplatform.admin.entity.OutboxEventEntity;
import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.query.Param;

import java.util.List;

public interface OutboxEventRepository extends JpaRepository<OutboxEventEntity, Long> {

    @Query(value = """
            SELECT * FROM outbox_events
            WHERE status = 'PENDING'
              AND ((aggregate_type = 'tool' AND event_type IN ('TOOL_UPSERT', 'TOOL_DELETE'))
                OR (aggregate_type = 'mcp_server' AND event_type IN ('MCP_UPSERT', 'MCP_DELETE')))
            ORDER BY id
            LIMIT :limit
            FOR UPDATE SKIP LOCKED
            """, nativeQuery = true)
    List<OutboxEventEntity> lockPending(@Param("limit") int limit);

    long countByStatus(String status);
}
