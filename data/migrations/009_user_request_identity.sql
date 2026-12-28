ALTER TABLE messages ADD COLUMN IF NOT EXISTS request_key VARCHAR(128);

CREATE UNIQUE INDEX IF NOT EXISTS idx_messages_user_request
    ON messages(request_key)
    WHERE role = 'user' AND request_key IS NOT NULL;

WITH matches AS (
    SELECT m.id, r.request_id,
           COUNT(*) OVER (PARTITION BY m.id) AS run_count,
           COUNT(*) OVER (PARTITION BY r.request_id) AS user_count
    FROM messages m
    JOIN agent_runs r ON r.session_id = m.session_id AND r.trace_id = m.trace_id
    WHERE m.role = 'user' AND m.request_key IS NULL
      AND m.trace_id IS NOT NULL AND m.trace_id <> ''
      AND r.request_id IS NOT NULL AND r.request_id <> ''
), candidates AS (
    SELECT id, request_id FROM matches WHERE run_count = 1 AND user_count = 1
)
UPDATE messages m SET request_key = c.request_id
FROM candidates c
WHERE m.id = c.id AND NOT EXISTS (
    SELECT 1 FROM messages existing
    WHERE existing.role = 'user' AND existing.request_key = c.request_id
);
