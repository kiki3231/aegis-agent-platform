package runstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

// PostgresStore 基于 PostgreSQL 的运行持久化。
type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(ctx context.Context, dsn string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, err
	}
	return &PostgresStore{pool: pool}, nil
}

func (s *PostgresStore) Close() { s.pool.Close() }

// Pool 暴露连接池，供 toolinv 等模块复用（勿二次 Close）。
func (s *PostgresStore) Pool() *pgxpool.Pool { return s.pool }

func (s *PostgresStore) CreateOrGet(ctx context.Context, p CreateParams) (*Run, bool, error) {
	if p.RequestID == "" {
		return nil, false, fmt.Errorf("request_id is required")
	}
	if p.ID == "" {
		return nil, false, fmt.Errorf("run id is required")
	}
	queryRow := s.pool.QueryRow
	var tx pgx.Tx
	if p.InitialCheckpoint != nil {
		if p.InitialCheckpoint.Kind == "" {
			return nil, false, fmt.Errorf("initial checkpoint requires a kind")
		}
		var err error
		tx, err = s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
		if err != nil {
			return nil, false, err
		}
		defer tx.Rollback(context.Background())
		queryRow = tx.QueryRow
	}
	const insert = `
INSERT INTO agent_runs (
  id, request_id, session_id, agent_id, agent_version, status,
  definition_snapshot, definition_hash, user_message, trace_id
) VALUES ($1,$2,$3,$4,$5,'PENDING',$6::jsonb,$7,$8,$9)
ON CONFLICT (request_id) DO NOTHING
RETURNING id, request_id, session_id, agent_id, agent_version, status,
  definition_snapshot, definition_hash, user_message, trace_id,
  last_event_seq, fencing_token, error_code, error_message, created_at, updated_at`
	row := queryRow(ctx, insert,
		p.ID, p.RequestID, p.SessionID, p.AgentID, p.AgentVersion,
		nullableJSON(p.DefinitionSnapshot), p.DefinitionHash, p.UserMessage, p.TraceID,
	)
	r, err := scanRun(row)
	if err == nil {
		if tx != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO run_checkpoints(run_id,checkpoint_seq,kind,payload)
VALUES ($1,1,$2,$3::jsonb)`, r.ID, p.InitialCheckpoint.Kind, string(p.InitialCheckpoint.Payload)); err != nil {
				return nil, false, err
			}
			if err := tx.Commit(ctx); err != nil {
				return nil, false, err
			}
		}
		return r, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, false, err
	}
	if tx != nil {
		if err := tx.Rollback(ctx); err != nil {
			return nil, false, err
		}
	}
	existing, err := s.GetByRequestID(ctx, p.RequestID)
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

func (s *PostgresStore) GetByRequestID(ctx context.Context, requestID string) (*Run, error) {
	const q = `
SELECT id, request_id, session_id, agent_id, agent_version, status,
  definition_snapshot, definition_hash, user_message, trace_id,
  last_event_seq, fencing_token, error_code, error_message, created_at, updated_at
FROM agent_runs WHERE request_id=$1`
	r, err := scanRun(s.pool.QueryRow(ctx, q, requestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *PostgresStore) GetByID(ctx context.Context, runID string) (*Run, error) {
	const q = `
SELECT id, request_id, session_id, agent_id, agent_version, status,
  definition_snapshot, definition_hash, user_message, trace_id,
  last_event_seq, fencing_token, error_code, error_message, created_at, updated_at
FROM agent_runs WHERE id=$1`
	r, err := scanRun(s.pool.QueryRow(ctx, q, runID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *PostgresStore) ClaimOwnership(ctx context.Context, owner Ownership) (*Run, error) {
	if owner.RunID == "" || owner.Token <= 0 {
		return nil, fmt.Errorf("ownership requires a run id and positive token")
	}
	r, err := scanRun(s.pool.QueryRow(ctx, `
UPDATE agent_runs SET fencing_token=$2, updated_at=now()
WHERE id=$1 AND fencing_token<$2 AND status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
RETURNING id, request_id, session_id, agent_id, agent_version, status,
 definition_snapshot, definition_hash, user_message, trace_id,
 last_event_seq, fencing_token, error_code, error_message, created_at, updated_at`, owner.RunID, owner.Token))
	if err == nil {
		return r, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	r, err = s.GetByID(ctx, owner.RunID)
	if err != nil {
		return nil, err
	}
	if runstatus.Terminal(r.Status) {
		return r, ErrTerminal
	}
	return nil, ErrFenced
}

func (s *PostgresStore) UpdateStatus(ctx context.Context, runID string, from, to runstatus.Status, errCode, errMsg string) error {
	return s.updateStatus(ctx, Ownership{RunID: runID}, from, to, errCode, errMsg)
}

func (s *PostgresStore) UpdateStatusOwned(ctx context.Context, owner Ownership, from, to runstatus.Status, errCode, errMsg string) error {
	if owner.Token <= 0 {
		return fmt.Errorf("owned status requires a positive token")
	}
	return s.updateStatus(ctx, owner, from, to, errCode, errMsg)
}

func (s *PostgresStore) updateStatus(ctx context.Context, owner Ownership, from, to runstatus.Status, errCode, errMsg string) error {
	if err := runstatus.Transition(from, to); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE agent_runs
SET status=$1, error_code=$2, error_message=$3, updated_at=now()
WHERE id=$4 AND status=$5 AND fencing_token=$6`, string(to), errCode, errMsg, owner.RunID, string(from), owner.Token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		r, err := s.GetByID(ctx, owner.RunID)
		if err != nil {
			return err
		}
		if r.FencingToken != owner.Token {
			return ErrFenced
		}
		return fmt.Errorf("status mismatch: have %s want %s", r.Status, from)
	}
	return nil
}

func (s *PostgresStore) AppendEvent(ctx context.Context, e Event) error {
	return s.AppendEventsBatch(ctx, []Event{e})
}

// AppendEventsBatch 在单事务 + 单次 fencing 校验 + 单条 UNNEST 批量插入内写入多条事件，
// 将逐 token 流式的 N 次事务/锁竞争收敛为 1 次。
func (s *PostgresStore) AppendEventsBatch(ctx context.Context, events []Event) error {
	if err := validateEventBatch(events); err != nil {
		return err
	}
	if len(events) == 0 {
		return nil
	}
	runID := events[0].RunID
	token := events[0].FencingToken
	seqs := make([]int64, len(events))
	types := make([]string, len(events))
	datas := make([]string, len(events))
	agents := make([]string, len(events))
	statuses := make([]string, len(events))
	for i, e := range events {
		seqs[i] = e.EventSeq
		types[i] = e.EventType
		datas[i] = nullableJSON(e.Data)
		agents[i] = e.AgentName
		statuses[i] = string(e.RunStatus)
	}

	// 同一语句内锁定 owner、追加事件并投影状态。重复事件没有 RETURNING 行，
	// 因此不能借重放覆盖状态，也无需额外的 BEGIN/COMMIT 网络往返。
	tag, err := s.pool.Exec(ctx, `
WITH owner AS MATERIALIZED (
  SELECT id, last_event_seq FROM agent_runs
  WHERE id=$1 AND fencing_token=$7
  FOR UPDATE
), inserted AS (
  INSERT INTO run_events (run_id, event_seq, event_type, data, agent_name, run_status)
  SELECT owner.id, event_seq, event_type, data::jsonb, agent_name, run_status
  FROM owner CROSS JOIN unnest($2::bigint[], $3::text[], $4::text[], $5::text[], $6::text[])
    AS event(event_seq, event_type, data, agent_name, run_status)
  ON CONFLICT (run_id, event_seq) DO NOTHING
  RETURNING event_seq, run_status
), projected AS (
  SELECT MAX(event_seq) AS max_seq,
    COALESCE(
      (array_agg(run_status ORDER BY event_seq) FILTER
        (WHERE run_status IN ('SUCCEEDED','FAILED','CANCELLED')))[1],
      (array_agg(run_status ORDER BY event_seq DESC) FILTER (WHERE run_status <> ''))[1]
    ) AS next_status
  FROM inserted WHERE event_seq > (SELECT last_event_seq FROM owner)
)
UPDATE agent_runs AS run
SET last_event_seq = GREATEST(run.last_event_seq, COALESCE(projected.max_seq, 0)),
    status = CASE
      WHEN run.status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
        THEN COALESCE(projected.next_status, run.status)
      ELSE run.status
    END,
    updated_at = now()
FROM owner, projected WHERE run.id = owner.id`,
		runID, seqs, types, datas, agents, statuses, token)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if qerr := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_runs WHERE id=$1)`, runID).Scan(&exists); qerr != nil {
			return qerr
		}
		if !exists {
			return ErrNotFound
		}
		return ErrFenced
	}
	return nil
}

func (s *PostgresStore) ListEventsAfter(ctx context.Context, runID string, afterSeq int64) ([]Event, error) {
	rows, err := s.pool.Query(ctx, `
SELECT run_id, event_seq, event_type, data, agent_name, run_status, created_at
FROM run_events WHERE run_id=$1 AND event_seq>$2 ORDER BY event_seq ASC`, runID, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Event, 0)
	for rows.Next() {
		var e Event
		var status string
		var data []byte
		if err := rows.Scan(&e.RunID, &e.EventSeq, &e.EventType, &data, &e.AgentName, &status, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Data = data
		e.RunStatus = runstatus.Status(status)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *PostgresStore) SaveCheckpoint(ctx context.Context, runID, kind string, payload []byte) (Checkpoint, error) {
	return s.saveCheckpoint(ctx, Ownership{RunID: runID}, kind, payload)
}

func (s *PostgresStore) SaveCheckpointOwned(ctx context.Context, owner Ownership, kind string, payload []byte) (Checkpoint, error) {
	if owner.Token <= 0 {
		return Checkpoint{}, fmt.Errorf("owned checkpoint requires a positive token")
	}
	return s.saveCheckpoint(ctx, owner, kind, payload)
}

func (s *PostgresStore) saveCheckpoint(ctx context.Context, owner Ownership, kind string, payload []byte) (Checkpoint, error) {
	runID := owner.RunID
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return Checkpoint{}, err
	}
	defer tx.Rollback(ctx)
	var token int64
	if err := tx.QueryRow(ctx, `SELECT fencing_token FROM agent_runs WHERE id=$1 FOR UPDATE`, runID).Scan(&token); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Checkpoint{}, ErrNotFound
		}
		return Checkpoint{}, err
	}
	if token != owner.Token {
		return Checkpoint{}, ErrFenced
	}

	var next int64
	err = tx.QueryRow(ctx, `
SELECT COALESCE(MAX(checkpoint_seq), 0) + 1 FROM run_checkpoints WHERE run_id=$1`, runID).Scan(&next)
	if err != nil {
		return Checkpoint{}, err
	}
	var created time.Time
	err = tx.QueryRow(ctx, `
INSERT INTO run_checkpoints (run_id, checkpoint_seq, kind, payload)
VALUES ($1,$2,$3,$4::jsonb)
RETURNING created_at`, runID, next, kind, nullableJSON(payload)).Scan(&created)
	if err != nil {
		return Checkpoint{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Checkpoint{}, err
	}
	return Checkpoint{
		RunID:         runID,
		CheckpointSeq: next,
		Kind:          kind,
		Payload:       append([]byte(nil), payload...),
		CreatedAt:     created,
	}, nil
}

func (s *PostgresStore) LatestCheckpoint(ctx context.Context, runID string) (*Checkpoint, error) {
	var cp Checkpoint
	var payload []byte
	err := s.pool.QueryRow(ctx, `
SELECT run_id, checkpoint_seq, kind, payload, created_at
FROM run_checkpoints WHERE run_id=$1
ORDER BY checkpoint_seq DESC LIMIT 1`, runID).Scan(
		&cp.RunID, &cp.CheckpointSeq, &cp.Kind, &payload, &cp.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cp.Payload = payload
	return &cp, nil
}

func (s *PostgresStore) ListNonTerminalUpdatedBefore(ctx context.Context, before time.Time) ([]Run, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, request_id, session_id, agent_id, agent_version, status,
  definition_snapshot, definition_hash, user_message, trace_id,
  last_event_seq, fencing_token, error_code, error_message, created_at, updated_at
FROM agent_runs
WHERE status NOT IN ('SUCCEEDED','FAILED','CANCELLED')
  AND updated_at < $1
ORDER BY updated_at ASC
LIMIT 100`, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Run, 0)
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

type scannable interface {
	Scan(dest ...any) error
}

func scanRun(row scannable) (*Run, error) {
	var r Run
	var status string
	var snap []byte
	if err := row.Scan(
		&r.ID, &r.RequestID, &r.SessionID, &r.AgentID, &r.AgentVersion, &status,
		&snap, &r.DefinitionHash, &r.UserMessage, &r.TraceID,
		&r.LastEventSeq, &r.FencingToken, &r.ErrorCode, &r.ErrorMessage, &r.CreatedAt, &r.UpdatedAt,
	); err != nil {
		return nil, err
	}
	r.Status = runstatus.Status(status)
	r.DefinitionSnapshot = snap
	return &r, nil
}

func nullableJSON(b []byte) string {
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}

// Ensure schema helper for tests — ignore duplicate object errors.
func ApplyMigration(ctx context.Context, pool *pgxpool.Pool, sql string) error {
	_, err := pool.Exec(ctx, sql)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42P07" { // duplicate_table
		return nil
	}
	return err
}
