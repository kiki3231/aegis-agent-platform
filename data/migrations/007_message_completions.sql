ALTER TABLE messages ADD COLUMN IF NOT EXISTS completion_key VARCHAR(192);

WITH unambiguous_runs AS (
    SELECT session_id, trace_id, MIN(id) AS run_id
    FROM agent_runs
    WHERE status = 'SUCCEEDED' AND trace_id IS NOT NULL AND trace_id <> ''
    GROUP BY session_id, trace_id
    HAVING COUNT(*) = 1
), candidates AS (
    SELECT m.id, r.run_id,
           ROW_NUMBER() OVER (PARTITION BY m.session_id, r.run_id ORDER BY m.id) AS occurrence
    FROM messages m JOIN unambiguous_runs r ON r.session_id = m.session_id AND r.trace_id = m.trace_id
    WHERE m.completion_key IS NULL AND m.role = 'assistant'
      AND m.tool_calls IS NULL AND m.tool_results IS NULL AND m.content <> ''
)
UPDATE messages m SET completion_key = 'run:' || c.run_id
FROM candidates c
WHERE m.id = c.id AND c.occurrence = 1
  AND NOT EXISTS (
      SELECT 1 FROM messages existing
      WHERE existing.session_id = m.session_id AND existing.completion_key = 'run:' || c.run_id
  );

CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_completion
    ON messages(session_id, completion_key) WHERE completion_key IS NOT NULL;
