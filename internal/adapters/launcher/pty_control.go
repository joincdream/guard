package launcher

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	controlSocketTimeout  = 2 * time.Second
	controlMaxPayloadSize = 64 * 1024 // 64KB
	promptSubmitDelay     = 50 * time.Millisecond
)

type controlRequest struct {
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	Lines int    `json:"lines,omitempty"`
}

type controlResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type tailControlResponse struct {
	OK        bool       `json:"ok"`
	Lines     []string   `json:"lines"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// ptyWriter serializes concurrent writes to a PTY master descriptor (stdin relay vs socket push).
type ptyWriter struct {
	mu          sync.Mutex
	w           io.Writer
	submitDelay time.Duration
}

func newPTYWriter(w io.Writer, submitDelay time.Duration) *ptyWriter {
	return &ptyWriter{
		w:           w,
		submitDelay: submitDelay,
	}
}

// WriteRaw writes raw bytes (e.g. host stdin) under the PTY write mutex.
func (p *ptyWriter) WriteRaw(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.w.Write(data)
}

// WritePrompt sanitizes text, writes the prompt body to the PTY, pauses briefly so raw-mode TUIs
// do not treat text+CR as a bracketed paste, and then submits Enter (\r) separately.
// The entire sequence is guarded by p.mu so concurrent pushes or keystrokes cannot interleave.
func (p *ptyWriter) WritePrompt(text string) error {
	clean := sanitizePromptText(text)
	if clean == "" {
		return errors.New("prompt text is empty after sanitization")
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, err := p.w.Write([]byte(clean)); err != nil {
		return err
	}
	if p.submitDelay > 0 {
		time.Sleep(p.submitDelay)
	}
	_, err := p.w.Write([]byte("\r"))
	return err
}

// sanitizePromptText replaces ASCII control characters (\r, \n, 0x00-0x1f, 0x7f) with spaces
// and collapses repeated whitespace to prevent terminal injection.
func sanitizePromptText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\r' || r == '\n' || (r >= 0x00 && r <= 0x1f) || r == 0x7f {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// startControlSocketWithTail creates a mode-0600 Unix domain socket listener at sockPath and serves
// single-line NDJSON prompt push and read-only tail requests until the returned listener is closed.
func startControlSocketWithTail(
	sockPath string,
	onPrompt func(string) error,
	onTail func(int) ([]string, time.Time),
) (net.Listener, error) {
	if strings.TrimSpace(sockPath) == "" {
		return nil, errors.New("control socket path is required")
	}
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, err
	}
	_ = os.Remove(sockPath)

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		_ = os.Remove(sockPath)
		return nil, err
	}

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go handleControlConn(conn, onPrompt, onTail)
		}
	}()

	return ln, nil
}

func handleControlConn(
	conn net.Conn,
	onPrompt func(string) error,
	onTail func(int) ([]string, time.Time),
) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(controlSocketTimeout))

	reader := bufio.NewReader(io.LimitReader(conn, controlMaxPayloadSize))
	line, err := reader.ReadBytes('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		writeControlResponse(conn, controlResponse{OK: false, Error: "read failed"})
		return
	}
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" {
		writeControlResponse(conn, controlResponse{OK: false, Error: "empty request"})
		return
	}

	var req controlRequest
	if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
		writeControlResponse(conn, controlResponse{OK: false, Error: "invalid json"})
		return
	}

	switch req.Type {
	case "prompt":
		clean := sanitizePromptText(req.Text)
		if clean == "" {
			writeControlResponse(conn, controlResponse{OK: false, Error: "empty prompt"})
			return
		}
		if onPrompt == nil {
			writeControlResponse(conn, controlResponse{OK: false, Error: "prompt handler unavailable"})
			return
		}
		if err := onPrompt(clean); err != nil {
			writeControlResponse(conn, controlResponse{OK: false, Error: err.Error()})
			return
		}
		writeControlResponse(conn, controlResponse{OK: true})
	case "tail":
		if onTail == nil {
			writeControlResponse(conn, controlResponse{OK: false, Error: "unsupported type"})
			return
		}
		lines, updatedAt := onTail(req.Lines)
		if lines == nil {
			lines = []string{}
		}
		resp := tailControlResponse{
			OK:    true,
			Lines: lines,
		}
		if !updatedAt.IsZero() {
			ts := updatedAt.UTC()
			resp.UpdatedAt = &ts
		}
		writeTailResponse(conn, resp)
	default:
		writeControlResponse(conn, controlResponse{OK: false, Error: "unsupported type"})
	}
}

func writeControlResponse(w io.Writer, resp controlResponse) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	data = append(data, '\n')
	_, _ = w.Write(data)
}

func writeTailResponse(w io.Writer, resp tailControlResponse) {
	for {
		data, err := json.Marshal(resp)
		if err != nil {
			return
		}
		if len(data)+1 <= controlMaxPayloadSize || len(resp.Lines) == 0 {
			data = append(data, '\n')
			_, _ = w.Write(data)
			return
		}
		// Drop oldest leading line until serialized NDJSON stays within 64KB.
		resp.Lines = resp.Lines[1:]
	}
}
