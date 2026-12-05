package middleware_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
	"guard/internal/adapters/web/internal/middleware"
)

func decodeStrictError(t *testing.T, body []byte) schema.ErrorResponse {
	t.Helper()
	var resp schema.ErrorResponse
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&resp); err != nil {
		t.Fatalf("strict decode ErrorResponse failed: %v (body=%q)", err, string(body))
	}
	return resp
}

func TestMiddleware_OriginCheck(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("ok")); err != nil {
			t.Errorf("write ok: %v", err)
		}
	})
	h := mw.OriginCheck(okHandler)

	allowedCases := []struct {
		name   string
		method string
		origin string
	}{
		{"GET with external origin", http.MethodGet, "https://evil.example.com"},
		{"HEAD with external origin", http.MethodHead, "https://evil.example.com"},
		{"POST without origin", http.MethodPost, ""},
		{"PUT without origin", http.MethodPut, ""},
		{"PATCH without origin", http.MethodPatch, ""},
		{"DELETE without origin", http.MethodDelete, ""},
		{"POST localhost custom port", http.MethodPost, "http://localhost:5173"},
		{"POST 127.0.0.1 default port", http.MethodPost, "http://127.0.0.1:8787"},
		{"POST IPv6 loopback", http.MethodPost, "http://[::1]:18787"},
		{"POST https localhost", http.MethodPost, "https://localhost:3000"},
	}

	for _, tc := range allowedCases {
		t.Run("allow/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/messages", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("expected 200 OK, got %d (body=%q)", rec.Code, rec.Body.String())
			}
		})
	}

	blockedCases := []struct {
		name   string
		method string
		origin string
	}{
		{"POST external domain", http.MethodPost, "https://evil.example.com"},
		{"PUT external domain", http.MethodPut, "https://evil.example.com"},
		{"PATCH external domain", http.MethodPatch, "https://evil.example.com"},
		{"DELETE external domain", http.MethodDelete, "https://evil.example.com"},
		{"POST spoofed localhost subdomain", http.MethodPost, "http://localhost.evil.com"},
		{"POST malformed origin", http.MethodPost, "://not-a-valid-url"},
	}

	for _, tc := range blockedCases {
		t.Run("block/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/messages", nil)
			req.Header.Set("Origin", tc.origin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("expected 403 Forbidden, got %d (body=%q)", rec.Code, rec.Body.String())
			}
			errResp := decodeStrictError(t, rec.Body.Bytes())
			if errResp.Error.Code != schema.ErrCodeForbiddenOrigin {
				t.Errorf("expected error code %q, got %q", schema.ErrCodeForbiddenOrigin, errResp.Error.Code)
			}
		})
	}
}

func TestMiddleware_Recover(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))
	panicHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("secret internal panic detail")
	})

	req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	rec := httptest.NewRecorder()
	mw.Recover(panicHandler).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error, got %d (body=%q)", rec.Code, rec.Body.String())
	}
	errResp := decodeStrictError(t, rec.Body.Bytes())
	if errResp.Error.Code != schema.ErrCodeInternal {
		t.Errorf("expected error code %q, got %q", schema.ErrCodeInternal, errResp.Error.Code)
	}
	if strings.Contains(rec.Body.String(), "secret internal panic detail") {
		t.Errorf("panic detail leaked in HTTP response body: %q", rec.Body.String())
	}
}

func TestMiddleware_LoggingPreservesStatusAndFlusher(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))

	flushed := false
	sseHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("Logging middleware wrapped ResponseWriter without preserving http.Flusher")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
		if _, err := w.Write([]byte("event: ping\n\n")); err != nil {
			t.Errorf("write sse: %v", err)
		}
		flusher.Flush()
		flushed = true
	})

	req := httptest.NewRequest(http.MethodGet, "/api/events", nil)
	rec := httptest.NewRecorder()
	mw.Logging(sseHandler).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("expected 201 Created, got %d", rec.Code)
	}
	if rec.Body.String() != "event: ping\n\n" {
		t.Errorf("unexpected body: %q", rec.Body.String())
	}
	if !flushed || !rec.Flushed {
		t.Errorf("expected Flush() to reach underlying ResponseWriter (flushed=%v, rec.Flushed=%v)", flushed, rec.Flushed)
	}
}

// TC-BE-MW-01 & TC-BE-MW-02: X-Request-Id adoption, validation, and injection-safe generation.
func TestMiddleware_RequestID_ValidAndInvalid(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))
	generatedRe := regexp.MustCompile(`^req-[0-9a-f]{16}$`)

	var capturedCtxID string
	h := mw.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedCtxID = contract.RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	// TC-BE-MW-01: valid incoming header is adopted.
	t.Run("valid header adopted", func(t *testing.T) {
		capturedCtxID = ""
		req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
		req.Header.Set(schema.RequestIDHeader, "client.req_01-abc")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		gotHdr := rec.Header().Get(schema.RequestIDHeader)
		if gotHdr != "client.req_01-abc" {
			t.Fatalf("expected response header %q, got %q", "client.req_01-abc", gotHdr)
		}
		if capturedCtxID != "client.req_01-abc" {
			t.Fatalf("expected context request_id %q, got %q", "client.req_01-abc", capturedCtxID)
		}
	})

	// TC-BE-MW-02: missing or invalid headers are replaced with req-<16hex>.
	invalidCases := []struct {
		name string
		raw  string
	}{
		{"missing", ""},
		{"contains space", "bad id"},
		{"contains crlf", "bad\r\nid"},
		{"contains slash", "../etc/passwd"},
		{"exceeds 64 chars", strings.Repeat("a", 65)},
	}
	for _, tc := range invalidCases {
		t.Run("generated/"+tc.name, func(t *testing.T) {
			capturedCtxID = ""
			req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
			if tc.raw != "" {
				req.Header.Set(schema.RequestIDHeader, tc.raw)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			gotHdr := rec.Header().Get(schema.RequestIDHeader)
			if !generatedRe.MatchString(gotHdr) {
				t.Fatalf("expected generated req-<16hex>, got %q", gotHdr)
			}
			if capturedCtxID != gotHdr {
				t.Fatalf("context request_id %q != response header %q", capturedCtxID, gotHdr)
			}
		})
	}
}

// TC-BE-MW-03: RequestID -> Recover -> Logging -> OriginCheck chain populates ErrorDetail.RequestID on 403 & 500.
func TestMiddleware_Chain_RequestIDInErrorResponses(t *testing.T) {
	mw := middleware.NewMiddlewareSet(slog.New(slog.NewTextHandler(io.Discard, nil)))
	chain := func(next http.Handler) http.Handler {
		return mw.RequestID(mw.Recover(mw.Logging(mw.OriginCheck(next))))
	}

	t.Run("403 FORBIDDEN_ORIGIN includes matching request_id", func(t *testing.T) {
		h := chain(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		req := httptest.NewRequest(http.MethodPost, "/api/messages", nil)
		req.Header.Set("Origin", "https://evil.example.com")
		req.Header.Set(schema.RequestIDHeader, "req-origin-check-1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
		errResp := decodeStrictError(t, rec.Body.Bytes())
		if errResp.Error.Code != schema.ErrCodeForbiddenOrigin {
			t.Errorf("expected %q, got %q", schema.ErrCodeForbiddenOrigin, errResp.Error.Code)
		}
		gotHdr := rec.Header().Get(schema.RequestIDHeader)
		if gotHdr != "req-origin-check-1" || errResp.Error.RequestID != gotHdr {
			t.Errorf("request_id mismatch: header=%q body=%q", gotHdr, errResp.Error.RequestID)
		}
	})

	t.Run("500 INTERNAL_ERROR panic includes matching request_id without leaking panic", func(t *testing.T) {
		h := chain(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			panic("super-secret-panic")
		}))
		req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", rec.Code)
		}
		errResp := decodeStrictError(t, rec.Body.Bytes())
		if errResp.Error.Code != schema.ErrCodeInternal {
			t.Errorf("expected %q, got %q", schema.ErrCodeInternal, errResp.Error.Code)
		}
		gotHdr := rec.Header().Get(schema.RequestIDHeader)
		if gotHdr == "" || errResp.Error.RequestID != gotHdr {
			t.Errorf("expected non-empty matching request_id: header=%q body=%q", gotHdr, errResp.Error.RequestID)
		}
		if strings.Contains(rec.Body.String(), "super-secret-panic") {
			t.Errorf("panic detail leaked in response body: %q", rec.Body.String())
		}
	})
}
