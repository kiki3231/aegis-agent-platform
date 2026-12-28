package runstore

import "fmt"

func validateEventBatch(events []Event) error {
	if len(events) == 0 {
		return nil
	}
	first := events[0]
	if first.RunID == "" {
		return fmt.Errorf("event run_id is required")
	}
	if first.FencingToken < 0 {
		return fmt.Errorf("event fencing token must be nonnegative")
	}
	for _, event := range events {
		if event.RunID != first.RunID {
			return fmt.Errorf("event batch must belong to one run")
		}
		if event.FencingToken != first.FencingToken {
			return fmt.Errorf("event batch must belong to one fencing token")
		}
		if event.EventSeq <= 0 {
			return fmt.Errorf("event_seq must be positive")
		}
	}
	return nil
}
