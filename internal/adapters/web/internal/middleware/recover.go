package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

func recoverMiddleware(logger *slog.Logger) contract.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := &statusRecorder{
				ResponseWriter: w,
				status:         http.StatusOK,
			}
			defer func() {
				recovered := recover()
				if recovered == nil {
					return
				}
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				logger.Error(
					"panic recovered in http handler",
					"panic", recovered,
					"method", r.Method,
					"path", r.URL.Path,
					"request_id", contract.RequestIDFromContext(r.Context()),
					"stack", string(debug.Stack()),
				)
				if !rec.wroteHeader {
					writeJSONError(
						rec,
						r,
						http.StatusInternalServerError,
						schema.ErrCodeInternal,
						"internal server error",
						logger,
					)
				}
			}()
			next.ServeHTTP(rec, r)
		})
	}
}
