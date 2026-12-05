package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

var validRequestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func requestIDMiddleware() contract.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			reqID := resolveRequestID(r.Header.Get(schema.RequestIDHeader))
			w.Header().Set(schema.RequestIDHeader, reqID)
			ctx := contract.WithRequestID(r.Context(), reqID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func resolveRequestID(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if validRequestIDPattern.MatchString(trimmed) {
		return trimmed
	}
	return generateRequestID()
}

func generateRequestID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("req-%016x", time.Now().UnixNano())
	}
	return "req-" + hex.EncodeToString(buf[:])
}
