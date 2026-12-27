package runstore

import "errors"

var (
	ErrNotFound = errors.New("run not found")
	ErrFenced   = errors.New("runstore: fenced by newer token")
	ErrTerminal = errors.New("runstore: run is terminal")
)
