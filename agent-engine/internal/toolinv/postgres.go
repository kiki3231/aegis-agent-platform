package toolinv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore 基于 PostgreSQL 的工具调用审计。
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

// NewPostgresStoreFromPool 复用已有连接池（与 runstore 共享）。
func NewPostgresStoreFromPool(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) Close() {
	if s.pool != nil {
		s.pool.Close()
	}
}

func (s *PostgresStore) Prepare(ctx context.Context, p PrepareParams) (*Invocation, bool, error) {
	if p.ID == "" {
		return nil, false, fmt.Errorf("invocation id is required")
	}
	if p.RunID == "" {
		return nil, false, fmt.Errorf("run_id is required")
	}
	if p.ToolName == "" {
		return nil, false, fmt.Errorf("tool_name is required")
	}
	args := p.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback(ctx)

	if p.IdempotencyKey != "" {
		existing, err := s.getByIdemTx(ctx, tx, p.IdempotencyKey)
		if err == nil {
			if err := tx.Commit(ctx); err != nil {
				return nil, false, err
			}
			return existing, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, false, err
		}
	}

	// 使用 SAVEPOINT 处理 23505 唯一冲突，避免 PG 事务进入 25P02 aborted 状态
	if _, spErr := tx.Exec(ctx, `SAVEPOINT sp_prepare_inv`); spErr != nil {
		return nil, false, spErr
	}
	const q = `
INSERT INTO tool_invocations (
  id, run_id, tool_name, call_id, status, idempotency_key, arguments, result_body
) VALUES ($1,$2,$3,$4,'PREPARED',NULLIF($5,''),$6::jsonb,'')
RETURNING id, run_id, tool_name, COALESCE(call_id,''), status, COALESCE(idempotency_key,''),
  arguments, result_digest, COALESCE(result_body,''), error_message, created_at, updated_at`
	inv, err := scanInv(tx.QueryRow(ctx, q,
		p.ID, p.RunID, p.ToolName, p.CallID, p.IdempotencyKey, string(args),
	))
	if err != nil {
		if p.IdempotencyKey != "" && isUniqueViolation(err) {
			if _, rbErr := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT sp_prepare_inv`); rbErr != nil {
				return nil, false, err
			}
			existing, gerr := s.getByIdemTx(ctx, tx, p.IdempotencyKey)
			if gerr != nil {
				return nil, false, err
			}
			if err := tx.Commit(ctx); err != nil {
				return nil, false, err
			}
			return existing, false, nil
		}
		return nil, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, err
	}
	return inv, true, nil
}

func (s *PostgresStore) UpdateStatus(ctx context.Context, id string, from, to Status, resultDigest, resultBody, errMsg string) error {
	if err := ValidateTransition(from, to); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
UPDATE tool_invocations
SET status=$1,
    result_digest=CASE WHEN $2 <> '' THEN $2 ELSE result_digest END,
    result_body=CASE WHEN $3 <> '' THEN $3 ELSE result_body END,
    error_message=CASE WHEN $4 <> '' THEN $4 ELSE error_message END,
    updated_at=now()
WHERE id=$5 AND status=$6`,
		string(to), resultDigest, resultBody, errMsg, id, string(from))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: transition %s->%s id=%s", ErrConflict, from, to, id)
	}
	return nil
}

func (s *PostgresStore) ResetForRetry(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `
UPDATE tool_invocations
SET status='PREPARED',
    result_digest='',
    result_body='',
    error_message='',
    updated_at=now()
WHERE id=$1 AND status='FAILED'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: reset for retry id=%s", ErrConflict, id)
	}
	return nil
}

func (s *PostgresStore) GetByID(ctx context.Context, id string) (*Invocation, error) {
	const q = `
SELECT id, run_id, tool_name, COALESCE(call_id,''), status, COALESCE(idempotency_key,''),
  arguments, result_digest, COALESCE(result_body,''), error_message, created_at, updated_at
FROM tool_invocations WHERE id=$1`
	inv, err := scanInv(s.pool.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return inv, err
}

func (s *PostgresStore) GetByIdempotencyKey(ctx context.Context, key string) (*Invocation, error) {
	if key == "" {
		return nil, ErrNotFound
	}
	return s.getByIdemTx(ctx, s.pool, key)
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *PostgresStore) getByIdemTx(ctx context.Context, q querier, key string) (*Invocation, error) {
	const sql = `
SELECT id, run_id, tool_name, COALESCE(call_id,''), status, COALESCE(idempotency_key,''),
  arguments, result_digest, COALESCE(result_body,''), error_message, created_at, updated_at
FROM tool_invocations WHERE idempotency_key=$1`
	inv, err := scanInv(q.QueryRow(ctx, sql, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return inv, err
}

func scanInv(row pgx.Row) (*Invocation, error) {
	var inv Invocation
	var status string
	var args []byte
	if err := row.Scan(
		&inv.ID, &inv.RunID, &inv.ToolName, &inv.CallID, &status, &inv.IdempotencyKey,
		&args, &inv.ResultDigest, &inv.ResultBody, &inv.ErrorMessage, &inv.CreatedAt, &inv.UpdatedAt,
	); err != nil {
		return nil, err
	}
	inv.Status = Status(status)
	inv.Arguments = append(json.RawMessage(nil), args...)
	return &inv, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
