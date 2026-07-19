package toolinv

import "errors"

var (
	ErrNotFound         = errors.New("tool invocation not found")
	ErrConflict         = errors.New("tool invocation status conflict")
	ErrUnknownNoRetry   = errors.New("previous tool result is UNKNOWN; manual reconciliation required")
	ErrInFlight         = errors.New("tool invocation already in flight")
	ErrDedupUnavailable = errors.New("idempotency dedup store unavailable (fail-closed)")
)
