package contract

import (
	"log/slog"
	"net/http"
)

// Middleware wraps an http.Handler with cross-cutting HTTP behavior.
type Middleware func(http.Handler) http.Handler

// MiddlewareSet groups the standard HTTP middlewares wired by the API router.
type MiddlewareSet struct {
	Recover     Middleware
	Logging     Middleware
	OriginCheck Middleware
}

// NewMiddlewareSetFunc is the constructor contract for internal/adapters/web/internal/middleware.
// NewMiddlewareSet is the only exported symbol allowed in the middleware package.
type NewMiddlewareSetFunc func(logger *slog.Logger) MiddlewareSet
