// Package schema defines transport-level request/response DTOs and SSE event
// payloads shared across the guard-web adapter layers.
package schema

// ErrorCode identifies a machine-readable API error category.
type ErrorCode string

const (
	// ErrCodeInvalidInput indicates malformed JSON or missing/invalid request fields.
	ErrCodeInvalidInput ErrorCode = "INVALID_INPUT"
	// ErrCodeForbiddenOrigin indicates a mutating request from a non-loopback origin.
	ErrCodeForbiddenOrigin ErrorCode = "FORBIDDEN_ORIGIN"
	// ErrCodePathOutsideWorkspace indicates a file read attempt escaping workspaceRoot.
	ErrCodePathOutsideWorkspace ErrorCode = "PATH_OUTSIDE_WORKSPACE"
	// ErrCodeNotFound indicates a missing thread, message, session, or file.
	ErrCodeNotFound ErrorCode = "NOT_FOUND"
	// ErrCodeInvalidTransition indicates an invalid or duplicate handoff state transition.
	ErrCodeInvalidTransition ErrorCode = "INVALID_TRANSITION"
	// ErrCodeFileTooLarge indicates a requested file exceeds the read size limit.
	ErrCodeFileTooLarge ErrorCode = "FILE_TOO_LARGE"
	// ErrCodeInternal indicates an unexpected internal server error.
	ErrCodeInternal ErrorCode = "INTERNAL_ERROR"
)

// ErrorDetail carries a structured error code and human-readable message.
type ErrorDetail struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// ErrorResponse is the standard JSON error envelope returned by guard-web APIs.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}
