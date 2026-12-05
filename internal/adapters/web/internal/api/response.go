package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	maxRequestBodyBytes   int64 = 1 << 20 // 1 MiB
	defaultRequestTimeout       = 10 * time.Second
)

func withRequestTimeout(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), defaultRequestTimeout)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any, allowEmpty bool) error {
	if r.Body == nil {
		if allowEmpty {
			return nil
		}
		return fmt.Errorf("%w: request body is required", contract.ErrInvalidInput)
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			if allowEmpty {
				return nil
			}
			return fmt.Errorf("%w: request body is required", contract.ErrInvalidInput)
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return fmt.Errorf("%w: request body exceeds 1MB", contract.ErrFileTooLarge)
		}
		return fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: unexpected trailing JSON content", contract.ErrInvalidInput)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Default().Warn("failed to encode API JSON response", "error", err)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code schema.ErrorCode, message string) {
	reqID := ""
	if r != nil {
		reqID = contract.RequestIDFromContext(r.Context())
	}
	writeJSON(w, status, schema.ErrorResponse{
		Error: schema.ErrorDetail{
			Code:      code,
			Message:   message,
			RequestID: reqID,
		},
	})
}

func writeDomainError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := mapDomainError(err)
	if status == http.StatusInternalServerError {
		reqID := ""
		if r != nil {
			reqID = contract.RequestIDFromContext(r.Context())
		}
		slog.Default().Error("internal API error", "error", err, "request_id", reqID)
	}
	writeError(w, r, status, code, msg)
}

func mapDomainError(err error) (int, schema.ErrorCode, string) {
	switch {
	case errors.Is(err, contract.ErrNotFound):
		return http.StatusNotFound, schema.ErrCodeNotFound, err.Error()
	case errors.Is(err, contract.ErrInvalidInput):
		return http.StatusBadRequest, schema.ErrCodeInvalidInput, err.Error()
	case errors.Is(err, contract.ErrInvalidTransition):
		return http.StatusConflict, schema.ErrCodeInvalidTransition, err.Error()
	case errors.Is(err, contract.ErrPathOutsideWorkspace):
		return http.StatusForbidden, schema.ErrCodePathOutsideWorkspace, err.Error()
	case errors.Is(err, contract.ErrForbiddenOrigin):
		return http.StatusForbidden, schema.ErrCodeForbiddenOrigin, err.Error()
	case errors.Is(err, contract.ErrFileTooLarge):
		return http.StatusRequestEntityTooLarge, schema.ErrCodeFileTooLarge, err.Error()
	default:
		return http.StatusInternalServerError, schema.ErrCodeInternal, "internal server error"
	}
}
