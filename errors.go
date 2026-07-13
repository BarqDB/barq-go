package barq

import (
	"errors"
	"fmt"
)

var (
	ErrClosed          = errors.New("barq: database is closed")
	ErrHandleClosed    = errors.New("barq: handle is closed")
	ErrUnknownClass    = errors.New("barq: unknown class")
	ErrUnknownProperty = errors.New("barq: unknown property")
)

// Error is an error reported by barq-core.
type Error struct {
	Code       int
	Categories uint
	Message    string
	Path       string
}

func (e *Error) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("barq: %s (%s, code %d)", e.Message, e.Path, e.Code)
	}
	return fmt.Sprintf("barq: %s (code %d)", e.Message, e.Code)
}
