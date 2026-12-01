package contract

import "net/http"

// Middleware wraps an http.Handler with cross-cutting HTTP behavior.
type Middleware func(http.Handler) http.Handler

// MiddlewareSet groups the standard HTTP middlewares wired by the API router.
type MiddlewareSet struct {
	Recover     Middleware
	Logging     Middleware
	OriginCheck Middleware
}
