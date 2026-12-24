// Package middleware implements cross-cutting HTTP middlewares (origin validation,
// panic recovery, and structured request logging) for guard-web.
package middleware

import (
	"bufio"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

// NewMiddlewareSet constructs the standard guard-web HTTP middleware bundle.
func NewMiddlewareSet(logger *slog.Logger) contract.MiddlewareSet {
	if logger == nil {
		logger = slog.Default()
	}
	return contract.MiddlewareSet{
		RequestID:   requestIDMiddleware(),
		Recover:     recoverMiddleware(logger),
		Logging:     loggingMiddleware(logger),
		OriginCheck: originCheckMiddleware(logger),
	}
}

func loggingMiddleware(logger *slog.Logger) contract.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{
				ResponseWriter: w,
				status:         http.StatusOK,
			}
			next.ServeHTTP(rec, r)
			logger.Info(
				"http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"request_id", contract.RequestIDFromContext(r.Context()),
			)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

var (
	_ http.Flusher  = (*statusRecorder)(nil)
	_ http.Hijacker = (*statusRecorder)(nil)
)

func (r *statusRecorder) WriteHeader(code int) {
	if r.wroteHeader {
		return
	}
	r.status = code
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(p)
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijack not supported")
	}
	if !r.wroteHeader {
		r.status = http.StatusSwitchingProtocols
		r.wroteHeader = true
	}
	return hijacker.Hijack()
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func writeJSONError(w http.ResponseWriter, r *http.Request, status int, code schema.ErrorCode, message string, logger *slog.Logger) {
	reqID := ""
	if r != nil {
		reqID = contract.RequestIDFromContext(r.Context())
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(schema.ErrorResponse{
		Error: schema.ErrorDetail{
			Code:      code,
			Message:   message,
			RequestID: reqID,
		},
	}); err != nil && logger != nil {
		logger.Warn("failed to encode middleware error response", "error", err, "request_id", reqID)
	}
}
