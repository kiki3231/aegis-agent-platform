package com.agentplatform.admin.repository;

import com.agentplatform.admin.entity.MessageEntity;
import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Modifying;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.query.Param;
import org.springframework.transaction.annotation.Transactional;

import java.util.List;
import java.util.Optional;

public interface MessageRepository extends JpaRepository<MessageEntity, Long> {
    List<MessageEntity> findBySessionIdOrderByIdAsc(String sessionId);

    @Query(value = """
            SELECT CAST(json_build_object('run_id', r.id, 'final_answer', e.data->>'final_answer') AS text)
            FROM agent_runs r JOIN run_events e ON e.run_id = r.id
            WHERE r.request_id = :requestId AND r.session_id = :sessionId
              AND r.agent_id = :agentId AND r.status = 'SUCCEEDED'
              AND e.event_type = 'done' AND e.agent_name = ''
            ORDER BY e.event_seq DESC LIMIT 1
            """, nativeQuery = true)
    Optional<String> findCompletedAnswer(@Param("sessionId") String sessionId,
                                        @Param("agentId") String agentId,
                                        @Param("requestId") String requestId);

    @Modifying
    @Transactional
    @Query(value = """
            INSERT INTO messages(session_id, role, content, trace_id, completion_key)
            VALUES (:sessionId, 'assistant', :answer, :traceId, :completionKey)
            ON CONFLICT (session_id, completion_key) WHERE completion_key IS NOT NULL DO NOTHING
            """, nativeQuery = true)
    int insertAssistantIfAbsent(@Param("sessionId") String sessionId,
                                @Param("answer") String answer,
                                @Param("traceId") String traceId,
                                @Param("completionKey") String completionKey);
}
