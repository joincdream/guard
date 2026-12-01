// Package contract defines the PLAN-owned interfaces, configuration structs,
// and sentinel errors separating the guard-web layers.
package contract

import "errors"

var (
	// ErrNotFound indicates a requested thread, message, session, or file does not exist.
	ErrNotFound = errors.New("resource not found")
	// ErrInvalidInput indicates invalid request parameters or payload fields.
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidTransition indicates a handoff state transition is not permitted.
	ErrInvalidTransition = errors.New("invalid status transition")
	// ErrPathOutsideWorkspace indicates a file path escapes the configured workspace root.
	ErrPathOutsideWorkspace = errors.New("path is outside workspace root")
	// ErrFileTooLarge indicates a file exceeds the maximum allowed read size.
	ErrFileTooLarge = errors.New("file exceeds maximum allowed size")
	// ErrForbiddenOrigin indicates a mutating request came from a non-loopback origin.
	ErrForbiddenOrigin = errors.New("forbidden request origin")
)
