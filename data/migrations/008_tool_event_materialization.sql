WITH matches AS (
    SELECT m.id, m.session_id, r.id AS run_id, e.event_seq,
           COUNT(*) OVER (PARTITION BY m.id) AS match_count
    FROM messages m
    JOIN agent_runs r ON r.session_id = m.session_id AND r.trace_id = m.trace_id
    JOIN run_events e ON e.run_id = r.id
    WHERE m.completion_key IS NULL AND e.agent_name = ''
      AND (
          (m.role = 'assistant' AND e.event_type = 'tool_call'
           AND CASE WHEN jsonb_typeof(m.tool_calls) = 'array' THEN jsonb_array_length(m.tool_calls) ELSE 0 END = 1
           AND m.tool_calls->0->>'id' = e.data->>'call_id')
          OR
          (m.role = 'tool' AND e.event_type = 'tool_result'
           AND m.tool_results->>'call_id' = e.data->>'call_id')
      )
), candidates AS (
    SELECT id, session_id, run_id, event_seq,
           ROW_NUMBER() OVER (PARTITION BY session_id, run_id, event_seq ORDER BY id) AS occurrence
    FROM matches WHERE match_count = 1
)
UPDATE messages m SET completion_key = 'event:' || c.run_id || ':' || c.event_seq
FROM candidates c
WHERE m.id = c.id AND c.occurrence = 1
  AND NOT EXISTS (
      SELECT 1 FROM messages existing
      WHERE existing.session_id = m.session_id
        AND existing.completion_key = 'event:' || c.run_id || ':' || c.event_seq
  );
