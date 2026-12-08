package resourcefs

import "errors"

// Stable errors allow hosts to map failures without interpreting error strings.
var (
	ErrPath             = errors.New("invalid project path")
	ErrReadOnly         = errors.New("read-only source")
	ErrConflict         = errors.New("file revision conflict")
	ErrTooLarge         = errors.New("file exceeds budget")
	ErrClosed           = errors.New("project closed")
	ErrNotReady         = errors.New("index not ready")
	ErrUnsupported      = errors.New("no parser for file")
	ErrRecoveryConflict = errors.New("recovery requires conflict resolution")
)
