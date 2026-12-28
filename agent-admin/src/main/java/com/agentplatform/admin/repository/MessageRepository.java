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
            SELECT CAST(json_build_object('session_id', session_id, 'agent_id', agent_id,
                       'trace_id', trace_id, 'user_message', user_message) AS text)
            FROM agent_runs WHERE request_id = :requestId
            """, nativeQuery = true)
    Optional<String> findRunRequestIdentity(@Param("requestId") String requestId);

    @Query(value = "SELECT EXISTS(SELECT 1 FROM agent_runs WHERE id = :runId)", nativeQuery = true)
    boolean runIdExists(@Param("runId") String runId);

    @Transactional
    @Query(value = """
            INSERT INTO messages(session_id, role, content, trace_id, request_key)
            VALUES (:sessionId, 'user', :message, :traceId, :requestKey)
            ON CONFLICT (request_key) WHERE role = 'user' AND request_key IS NOT NULL
            DO UPDATE SET request_key = EXCLUDED.request_key
            WHERE messages.session_id = EXCLUDED.session_id
            RETURNING *
            """, nativeQuery = true)
    Optional<MessageEntity> reserveUserRequest(@Param("sessionId") String sessionId,
                                              @Param("message") String message,
                                              @Param("traceId") String traceId,
                                              @Param("requestKey") String requestKey);

    @Query(value = """
            SELECT CAST(json_build_object('run_id', r.id, 'trace_id', r.trace_id, 'final_answer', e.data->>'final_answer') AS text)
            FROM agent_runs r JOIN run_events e ON e.run_id = r.id
            WHERE r.request_id = :requestId AND r.session_id = :sessionId
              AND r.agent_id = :agentId AND r.status = 'SUCCEEDED'
              AND e.event_type = 'done' AND e.agent_name = ''
            ORDER BY e.event_seq DESC LIMIT 1
            """, nativeQuery = true)
    Optional<String> findCompletedAnswer(@Param("sessionId") String sessionId,
                                        @Param("agentId") String agentId,
                                        @Param("requestId") String requestId);

    @Query(value = """
            SELECT CAST(json_build_object('run_id', r.id, 'trace_id', r.trace_id, 'event_seq', e.event_seq,
                       'event_type', e.event_type, 'data', e.data) AS text)
            FROM agent_runs r JOIN run_events e ON e.run_id = r.id
            WHERE r.request_id = :requestId AND r.session_id = :sessionId
              AND r.agent_id = :agentId AND r.status = 'SUCCEEDED'
              AND e.agent_name = '' AND e.event_type IN ('tool_call', 'tool_result')
            ORDER BY e.event_seq
            """, nativeQuery = true)
    List<String> findCompletedToolEvents(@Param("sessionId") String sessionId,
                                         @Param("agentId") String agentId,
                                         @Param("requestId") String requestId);

    @Modifying
    @Transactional
    @Query(value = """
            INSERT INTO messages(session_id, role, content, tool_calls, tool_results, trace_id, completion_key)
            VALUES (:sessionId, :role, :content, CAST(:toolCalls AS jsonb), CAST(:toolResults AS jsonb), :traceId, :eventKey)
            ON CONFLICT (session_id, completion_key) WHERE completion_key IS NOT NULL DO NOTHING
            """, nativeQuery = true)
    int insertEventIfAbsent(@Param("sessionId") String sessionId, @Param("role") String role,
                            @Param("content") String content, @Param("toolCalls") String toolCalls,
                            @Param("toolResults") String toolResults, @Param("traceId") String traceId,
                            @Param("eventKey") String eventKey);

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
