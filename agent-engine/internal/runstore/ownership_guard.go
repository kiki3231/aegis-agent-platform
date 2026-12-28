package runstore

import (
	"context"
	"fmt"

	"github.com/agent-platform/agent-engine/internal/runstatus"
)

// AssertOwnership checks the durable owner at an execution boundary. Callers
// also check their live lease. This check cannot make external effects atomic.
func AssertOwnership(ctx context.Context, store Store, owner Ownership) error {
	if owner.RunID == "" || owner.Token <= 0 {
		return fmt.Errorf("ownership requires a run id and positive token")
	}
	run, err := store.GetByID(ctx, owner.RunID)
	if err != nil {
		return err
	}
	if run.FencingToken != owner.Token || runstatus.Terminal(run.Status) {
		return ErrFenced
	}
	return nil
}
