package contract

import (
	"context"
	"log/slog"
	"net/http"
)

type requestIDContextKey struct{}

// WithRequestID returns a derived context carrying the validated request ID.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

// RequestIDFromContext returns the request ID stored in ctx, or "" if absent.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDContextKey{}).(string)
	return id
}

// Middleware wraps an http.Handler with cross-cutting HTTP behavior.
type Middleware func(http.Handler) http.Handler

// MiddlewareSet groups the standard HTTP middlewares wired by the API router.
type MiddlewareSet struct {
	RequestID   Middleware
	Recover     Middleware
	Logging     Middleware
	OriginCheck Middleware
}

// NewMiddlewareSetFunc is the constructor contract for internal/adapters/web/internal/middleware.
// NewMiddlewareSet is the only exported symbol allowed in the middleware package.
type NewMiddlewareSetFunc func(logger *slog.Logger) MiddlewareSet
