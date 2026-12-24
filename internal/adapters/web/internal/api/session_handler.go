package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

type sessionHandler struct {
	svc    contract.SessionService
	vaults contract.VaultManager
}

func (h *sessionHandler) resolveService(ctx context.Context, w http.ResponseWriter, r *http.Request) contract.SessionService {
	if h.vaults != nil {
		rt, err := h.vaults.Resolve(ctx, extractVaultID(r))
		if err != nil {
			writeDomainError(w, r, err)
			return nil
		}
		if rt != nil && rt.Sessions() != nil {
			return rt.Sessions()
		}
	}
	if h.svc == nil {
		writeError(w, r, http.StatusInternalServerError, schema.ErrCodeInternal, "session service unavailable")
		return nil
	}
	return h.svc
}

func (h *sessionHandler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/sessions", h.handleListSessions)
	mux.HandleFunc("GET /api/sessions/{id}/policy", h.handleGetSessionPolicy)
	mux.HandleFunc("GET /api/policies", h.handleGetWorkspacePolicies)
	mux.HandleFunc("POST /api/sessions/{id}/reset", h.handleResetViolations)
	mux.HandleFunc("PATCH /api/sessions/{id}/mode", h.handleUpdateMode)
	mux.HandleFunc("PATCH /api/sessions/{id}/scope", h.handleUpdateScope)
	mux.HandleFunc("POST /api/sessions/{id}/pause", h.handlePauseSession)
	mux.HandleFunc("POST /api/sessions/{id}/resume", h.handleResumeSession)
	mux.HandleFunc("GET /api/sessions/{id}/output", h.handleGetOutput)
	mux.HandleFunc("POST /api/sessions/{id}/prompt", h.handleSendPrompt)
	mux.HandleFunc("GET /api/sessions/{id}/terminal", h.handleTerminal)
}

func (h *sessionHandler) handleListSessions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.ListSessions(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetSessionPolicy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.GetSessionPolicy(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetWorkspacePolicies(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.GetWorkspacePolicies(ctx)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleResetViolations(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	resp, err := svc.ResetViolations(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleUpdateMode(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.UpdateSessionModeRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.UpdateMode(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleUpdateScope(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.UpdateSessionScopeRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.UpdateScope(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handlePauseSession(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.PauseSessionRequest
	if err := decodeJSONBody(w, r, &req, true); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.PauseSession(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleResumeSession(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.ResumeSessionRequest
	if err := decodeJSONBody(w, r, &req, true); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.ResumeSession(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleGetOutput(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	lines := 20
	if rawLines := strings.TrimSpace(r.URL.Query().Get("lines")); rawLines != "" {
		parsed, err := strconv.Atoi(rawLines)
		if err != nil || parsed <= 0 {
			writeError(w, r, http.StatusBadRequest, schema.ErrCodeInvalidInput, "lines must be a positive integer")
			return
		}
		if parsed > 100 {
			parsed = 100
		}
		lines = parsed
	}

	resp, err := svc.GetOutput(ctx, r.PathValue("id"), lines)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *sessionHandler) handleSendPrompt(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := withRequestTimeout(r)
	defer cancel()

	svc := h.resolveService(ctx, w, r)
	if svc == nil {
		return
	}

	var req schema.SendSessionPromptRequest
	if err := decodeJSONBody(w, r, &req, false); err != nil {
		writeDomainError(w, r, err)
		return
	}

	resp, err := svc.SendPrompt(ctx, r.PathValue("id"), req)
	if err != nil {
		writeDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

const (
	terminalDialTimeout      = 3 * time.Second
	terminalHandshakeTimeout = 2 * time.Second
	terminalWSReadLimit      = 64 * 1024  // 64 KiB client frame limit
	terminalSockLineLimit    = 128 * 1024 // 128 KiB launcher NDJSON line limit
)

type terminalHandshakeFrame struct {
	Type  string `json:"type"`
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	Cols  int    `json:"cols"`
	Rows  int    `json:"rows"`
}

type terminalClientFrame struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

type terminalErrorFrame struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type terminalTypeEnvelope struct {
	Type string `json:"type"`
}

var terminalAllowedOriginPatterns = []string{
	"localhost",
	"localhost:*",
	"127.0.0.1",
	"127.0.0.1:*",
	"[::1]",
	"[::1]:*",
}

func (h *sessionHandler) handleTerminal(w http.ResponseWriter, r *http.Request) {
	dialCtx, cancelDial := context.WithTimeout(r.Context(), terminalDialTimeout)
	defer cancelDial()

	svc := h.resolveService(dialCtx, w, r)
	if svc == nil {
		return
	}

	sock, err := svc.DialTerminal(dialCtx, r.PathValue("id"))
	if err != nil {
		if errors.Is(err, contract.ErrNotFound) || errors.Is(err, contract.ErrInvalidInput) ||
			errors.Is(err, contract.ErrForbiddenOrigin) || errors.Is(err, contract.ErrPathOutsideWorkspace) {
			writeDomainError(w, r, err)
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, schema.ErrCodeInternal, err.Error())
		return
	}

	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: terminalAllowedOriginPatterns,
	})
	if err != nil {
		_ = sock.Close()
		return
	}
	defer func() { _ = ws.CloseNow() }()
	defer func() { _ = sock.Close() }()

	ws.SetReadLimit(terminalWSReadLimit)
	bridgeTerminalWebSocket(r.Context(), ws, sock)
}

func bridgeTerminalWebSocket(ctx context.Context, ws *websocket.Conn, sock net.Conn) {
	_ = sock.SetDeadline(time.Now().Add(terminalHandshakeTimeout))
	if _, err := sock.Write([]byte("{\"type\":\"attach\"}\n")); err != nil {
		sendTerminalWSError(ctx, ws, "socket_unavailable", "세션 제어 소켓에 연결할 수 없습니다.")
		_ = ws.Close(websocket.StatusInternalError, "socket_unavailable")
		return
	}

	sockReader := bufio.NewReaderSize(sock, terminalSockLineLimit)
	firstLine, err := readNDJSONLine(sockReader, terminalSockLineLimit)
	if err != nil && !errors.Is(err, io.EOF) {
		sendTerminalWSError(ctx, ws, "handshake_failed", "세션 터미널 핸드셰이크에 실패했습니다.")
		_ = ws.Close(websocket.StatusInternalError, "handshake_failed")
		return
	}
	trimmedFirst := strings.TrimSpace(string(firstLine))
	if trimmedFirst == "" {
		sendTerminalWSError(ctx, ws, "handshake_failed", "세션 터미널 응답이 비어 있습니다.")
		_ = ws.Close(websocket.StatusInternalError, "handshake_failed")
		return
	}

	var handshake terminalHandshakeFrame
	if err := json.Unmarshal([]byte(trimmedFirst), &handshake); err != nil {
		sendTerminalWSError(ctx, ws, "invalid_response", "세션 터미널 응답을 해석할 수 없습니다.")
		_ = ws.Close(websocket.StatusInternalError, "invalid_response")
		return
	}

	if handshake.Type != "ready" {
		code, msg := classifyAttachError(handshake.Error)
		sendTerminalWSError(ctx, ws, code, msg)
		_ = ws.Close(websocket.StatusNormalClosure, code)
		return
	}

	_ = sock.SetDeadline(time.Time{})

	if err := ws.Write(ctx, websocket.MessageText, []byte(trimmedFirst)); err != nil {
		return
	}

	bridgeCtx, cancelBridge := context.WithCancel(ctx)
	defer cancelBridge()

	// Ensure blocked socket reads unblock promptly when context cancels.
	go func() {
		<-bridgeCtx.Done()
		_ = sock.Close()
	}()

	// WebSocket -> Launcher PTY control socket.
	wsReadDone := make(chan struct{})
	go func() {
		defer close(wsReadDone)
		defer cancelBridge()
		for {
			msgType, payload, readErr := ws.Read(bridgeCtx)
			if readErr != nil {
				return
			}
			if msgType != websocket.MessageText {
				continue
			}
			var frame terminalClientFrame
			if err := json.Unmarshal(payload, &frame); err != nil {
				continue
			}
			if frame.Type != "input" && frame.Type != "resize" {
				continue
			}
			encoded, err := json.Marshal(frame)
			if err != nil {
				continue
			}
			encoded = append(encoded, '\n')
			if _, writeErr := sock.Write(encoded); writeErr != nil {
				return
			}
		}
	}()

	// Launcher PTY control socket -> WebSocket.
	for {
		line, readErr := readNDJSONLine(sockReader, terminalSockLineLimit)
		if len(line) > 0 {
			trimmed := strings.TrimSpace(string(line))
			if trimmed != "" {
				if writeErr := ws.Write(bridgeCtx, websocket.MessageText, []byte(trimmed)); writeErr != nil {
					break
				}
				var env terminalTypeEnvelope
				if json.Unmarshal([]byte(trimmed), &env) == nil && env.Type == "exit" {
					_ = ws.Close(websocket.StatusNormalClosure, "session_closed")
					break
				}
			}
		}
		if readErr != nil {
			break
		}
	}

	cancelBridge()
	_ = sock.Close()
	<-wsReadDone
}

func classifyAttachError(raw string) (code string, message string) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "unsupported type":
		return "unsupported_launcher", "구버전 guard 런처로 실행된 세션입니다. 세션을 재시작하면 실시간 웹 터미널을 사용할 수 있습니다."
	case "too_many_clients":
		return "too_many_clients", "동시 터미널 연결 수 한도(8개)를 초과했습니다."
	case "session_closed":
		return "session_closed", "세션이 이미 종료되었습니다."
	default:
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			return "attach_failed", trimmed
		}
		return "attach_failed", "세션 터미널 연결에 실패했습니다."
	}
}

func sendTerminalWSError(ctx context.Context, ws *websocket.Conn, code, message string) {
	writeCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	payload, err := json.Marshal(terminalErrorFrame{
		Type:    "error",
		Code:    code,
		Message: message,
	})
	if err != nil {
		return
	}
	_ = ws.Write(writeCtx, websocket.MessageText, payload)
}

func readNDJSONLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > maxBytes {
			return nil, errors.New("line exceeds max payload size")
		}
		buf = append(buf, frag...)
		if err == nil {
			return buf, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return buf, err
	}
}
