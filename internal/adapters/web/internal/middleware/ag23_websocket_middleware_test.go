package middleware_test

import (
	"bufio"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/middleware"
)

func TestMiddleware_AG23_OriginCheck_WebSocketCSWSH(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := mw.OriginCheck(okHandler)

	blockedCases := []struct {
		name    string
		upgrade string
		origin  string
	}{
		{"WS external https origin", "websocket", "https://evil.example.com"},
		{"WS mixed-case Upgrade external origin", "WebSocket", "http://evil.example.com"},
		{"WS uppercase Upgrade external origin", "WEBSOCKET", "http://evil.example.com:8080"},
		{"WS spoofed localhost subdomain", "websocket", "http://localhost.evil.com"},
		{"WS spoofed 127.0.0.1 subdomain", "websocket", "http://127.0.0.1.evil.com"},
		{"WS null origin (sandboxed iframe CSWSH)", "websocket", "null"},
		{"WS file scheme origin", "websocket", "file://"},
		{"WS malformed origin", "websocket", "://bad-origin"},
	}

	for _, tc := range blockedCases {
		t.Run("block/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/sessions/sess-1/terminal", nil)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", tc.upgrade)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("expected 403 Forbidden for WS CSWSH (%s), got %d (body=%q)", tc.origin, rec.Code, rec.Body.String())
			}
			errResp := decodeStrictError(t, rec.Body.Bytes())
			if errResp.Error.Code != schema.ErrCodeForbiddenOrigin {
				t.Errorf("expected error code %q, got %q", schema.ErrCodeForbiddenOrigin, errResp.Error.Code)
			}
		})
	}

	allowedCases := []struct {
		name    string
		upgrade string
		origin  string
	}{
		{"WS localhost", "websocket", "http://localhost:8787"},
		{"WS 127.0.0.1", "websocket", "http://127.0.0.1:5173"},
		{"WS IPv6 loopback", "WebSocket", "http://[::1]:8787"},
		{"WS https localhost", "websocket", "https://localhost:3000"},
	}

	for _, tc := range allowedCases {
		t.Run("allow/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/sessions/sess-1/terminal", nil)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", tc.upgrade)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("expected 200 OK for allowed WS loopback origin %q, got %d (body=%q)", tc.origin, rec.Code, rec.Body.String())
			}
		})
	}
}

type mockHijackResponseWriter struct {
	*httptest.ResponseRecorder
	hijacked bool
}

func (m *mockHijackResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	m.hijacked = true
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, bufio.NewReadWriter(bufio.NewReader(c1), bufio.NewWriter(c1)), nil
}

func TestMiddleware_AG23_Logging_SupportsHijackerAndResponseController(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))

	calledDirect := false
	calledRC := false

	t.Run("direct_http_Hijacker_type_assertion", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Fatalf("Logging ResponseWriter does NOT implement http.Hijacker")
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Fatalf("Hijack() returned error: %v", err)
			}
			_ = conn.Close()
			calledDirect = true
		})

		mwWriter := &mockHijackResponseWriter{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest(http.MethodGet, "/api/sessions/s1/terminal", nil)
		mw.Recover(mw.RequestID(mw.Logging(mw.OriginCheck(handler)))).ServeHTTP(mwWriter, req)
		if !calledDirect || !mwWriter.hijacked {
			t.Fatalf("expected direct Hijack to delegate to underlying writer (called=%v hijacked=%v)", calledDirect, mwWriter.hijacked)
		}
	})

	t.Run("ResponseController_Hijack", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			rc := http.NewResponseController(w)
			conn, _, err := rc.Hijack()
			if err != nil {
				t.Fatalf("ResponseController.Hijack() failed: %v", err)
			}
			_ = conn.Close()
			calledRC = true
		})

		mwWriter := &mockHijackResponseWriter{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest(http.MethodGet, "/api/sessions/s1/terminal", nil)
		mw.Recover(mw.RequestID(mw.Logging(mw.OriginCheck(handler)))).ServeHTTP(mwWriter, req)
		if !calledRC || !mwWriter.hijacked {
			t.Fatalf("expected ResponseController.Hijack to delegate (called=%v hijacked=%v)", calledRC, mwWriter.hijacked)
		}
	})
}
