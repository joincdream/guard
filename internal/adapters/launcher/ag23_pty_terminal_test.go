package launcher_test

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"

	"guard/internal/adapters/launcher"
	"guard/internal/core"
	"guard/internal/hub/session"
)

type attachFrame struct {
	Type   string `json:"type"`
	OK     *bool  `json:"ok,omitempty"`
	Error  string `json:"error,omitempty"`
	Cols   int    `json:"cols,omitempty"`
	Rows   int    `json:"rows,omitempty"`
	Data   string `json:"data,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func dialAttach(t *testing.T, sockPath string) (net.Conn, *bufio.Reader, attachFrame) {
	t.Helper()
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("Dial unix %s: %v", sockPath, err)
	}
	if _, err := conn.Write([]byte(`{"type":"attach"}` + "\n")); err != nil {
		_ = conn.Close()
		t.Fatalf("Write attach handshake: %v", err)
	}
	r := bufio.NewReaderSize(conn, 256*1024)
	first, err := readAttachFrame(conn, r, 3*time.Second)
	if err != nil {
		_ = conn.Close()
		t.Fatalf("Read first attach frame: %v", err)
	}
	return conn, r, first
}

func readAttachFrame(conn net.Conn, r *bufio.Reader, timeout time.Duration) (attachFrame, error) {
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	line, err := r.ReadBytes('\n')
	if err != nil {
		return attachFrame{}, err
	}
	var f attachFrame
	if err := json.Unmarshal(line, &f); err != nil {
		return attachFrame{}, err
	}
	return f, nil
}

func sendAttachFrame(t *testing.T, conn net.Conn, frame any) {
	t.Helper()
	b, err := json.Marshal(frame)
	if err != nil {
		t.Fatalf("Marshal frame: %v", err)
	}
	b = append(b, '\n')
	_ = conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write(b); err != nil {
		t.Fatalf("Write frame: %v", err)
	}
}

func readOutputUntil(t *testing.T, conn net.Conn, r *bufio.Reader, marker string, timeout time.Duration) (string, []int) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var acc bytes.Buffer
	var chunkSizes []int
	for time.Now().Before(deadline) {
		rem := time.Until(deadline)
		if rem <= 0 {
			break
		}
		f, err := readAttachFrame(conn, r, rem)
		if err != nil {
			t.Fatalf("readOutputUntil(%q) failed after %d bytes: %v (acc=%q)", marker, acc.Len(), err, acc.String())
		}
		if f.Type == "output" {
			raw, decErr := base64.StdEncoding.DecodeString(f.Data)
			if decErr != nil {
				t.Fatalf("invalid base64 in output frame: %v", decErr)
			}
			chunkSizes = append(chunkSizes, len(raw))
			acc.Write(raw)
			if strings.Contains(acc.String(), marker) {
				return acc.String(), chunkSizes
			}
		}
	}
	t.Fatalf("timed out waiting for %q in attach stream; got %d bytes tail=%q", marker, acc.Len(), tailString(acc.String(), 200))
	return "", nil
}

func tailString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// TestAG23_Attach_Handshake_Replay128KiB_Chunk32KiB_And_RawANSI verifies:
// - attach handshake sends ready(cols, rows) and clears the 2s single-shot deadline
// - raw ANSI sequences (including cursor moves) are preserved untouched in replay/live output
// - replay buffer is capped at 128 KiB (retaining tail, dropping oldest head)
// - every single output frame carries at most 32 KiB of decoded raw bytes
func TestAG23_Attach_Handshake_Replay128KiB_Chunk32KiB_And_RawANSI(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag23-rep-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	// Emit an early sentinel, then ~180 KiB of payload, then ANSI cursor/color sentinel + final marker.
	script := `
stty -echo 2>/dev/null || true
printf 'EARLY_HEAD_DROPPED_0000\n'
i=0
block="0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
line="${block}${block}${block}${block}${block}${block}${block}${block}"
while [ "$i" -lt 360 ]; do
  printf 'L%04d:%s\n' "$i" "$line"
  i=$((i + 1))
done
printf '\033[32;1mRAW_ANSI_GREEN\033[0m\033[2;5HCURSOR_MOVE\n'
printf 'REPLAY_READY_END\n'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	// Wait until child has finished writing all ~180 KiB before we attach.
	_ = waitForTailMarker(t, sess.ControlSocketPath, "REPLAY_READY_END", 20)

	conn, r, first := dialAttach(t, sess.ControlSocketPath)
	defer conn.Close()

	if first.Type != "ready" {
		t.Fatalf("first attach frame want type=ready, got %+v", first)
	}
	if first.Cols <= 0 || first.Rows <= 0 {
		t.Errorf("ready frame must carry positive cols/rows, got cols=%d rows=%d", first.Cols, first.Rows)
	}

	replayStr, chunkSizes := readOutputUntil(t, conn, r, "REPLAY_READY_END", 5*time.Second)

	const maxReplay = 128 * 1024
	const maxChunk = 32 * 1024
	if len(replayStr) > maxReplay+1024 {
		t.Errorf("replay size %d bytes exceeded 128 KiB ring buffer cap (%d)", len(replayStr), maxReplay)
	}
	if strings.Contains(replayStr, "EARLY_HEAD_DROPPED_0000") {
		t.Errorf("expected oldest head sentinel to be evicted from 128 KiB ring buffer, but it was still present (replay=%d bytes)", len(replayStr))
	}
	if !strings.Contains(replayStr, "\x1b[32;1mRAW_ANSI_GREEN\x1b[0m\x1b[2;5HCURSOR_MOVE") {
		t.Errorf("expected raw ANSI color & cursor sequences preserved in attach output, tail=%q", tailString(replayStr, 300))
	}
	for idx, sz := range chunkSizes {
		if sz > maxChunk {
			t.Errorf("output frame #%d decoded size %d bytes exceeds 32 KiB chunk limit (%d)", idx, sz, maxChunk)
		}
	}

	// Verify the 2-second single-shot deadline was cleared: wait >2.2s idle then confirm connection is still alive.
	time.Sleep(2200 * time.Millisecond)
	sendAttachFrame(t, conn, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("done\r")),
	})

	// Expect exit frame when child terminates.
	gotExit := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f, err := readAttachFrame(conn, r, time.Until(deadline))
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("error waiting for exit frame: %v", err)
		}
		if f.Type == "exit" {
			gotExit = true
			if f.Reason == "" {
				t.Errorf("exit frame missing reason: %+v", f)
			}
			break
		}
	}
	if !gotExit {
		t.Errorf("expected exit frame on session termination, but stream ended without exit frame")
	}

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for launcher exit")
	}
}

// TestAG23_Attach_BidirectionalIO_UTF8_CtrlC_OversizedInput_And_MalformedFrames probes:
// - Normal ASCII + Korean UTF-8 input/output round-trip
// - Malformed JSON, unknown frame type, invalid base64 do NOT crash or wedge the session
// - Input exceeding 16 KiB limit is rejected (NOT delivered to PTY)
// - Ctrl+C (\x03) interrupts a blocking child command
func TestAG23_Attach_BidirectionalIO_UTF8_CtrlC_OversizedInput_And_MalformedFrames(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag23-io-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
trap 'printf "GOT_SIGINT_OK\n"; exit 0' INT
printf 'IO_READY\n'
while IFS= read -r line; do
  printf 'ECHO:%s\n' "$line"
  if [ "$line" = "WAIT_INT" ]; then
    sleep 30
  fi
done
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	conn, r, first := dialAttach(t, sess.ControlSocketPath)
	defer conn.Close()
	if first.Type != "ready" {
		t.Fatalf("want ready, got %+v", first)
	}
	_, _ = readOutputUntil(t, conn, r, "IO_READY", 5*time.Second)

	// 1. Send malformed JSON, unknown type, invalid base64 — launcher must survive.
	_, _ = conn.Write([]byte("{broken json\n"))
	sendAttachFrame(t, conn, map[string]any{"type": "unknown_op", "foo": "bar"})
	sendAttachFrame(t, conn, map[string]any{"type": "input", "data": "!!!NOT_BASE64!!!"})

	// 2. Send oversized input (>16 KiB: 16*1024 + 64 bytes with unique marker).
	// Spec: "디코딩 후 최대 16 KiB 상한". It MUST NOT be written to PTY.
	oversized := strings.Repeat("Z", 16*1024+32) + "OVERSIZE_LEAK\r"
	sendAttachFrame(t, conn, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte(oversized)),
	})

	// 3. Send valid Korean UTF-8 input — verify it succeeds AND oversized did not leak before it.
	sendAttachFrame(t, conn, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("안녕_AG23_테스트\r")),
	})

	out, _ := readOutputUntil(t, conn, r, "ECHO:안녕_AG23_테스트", 5*time.Second)
	if strings.Contains(out, "OVERSIZE_LEAK") {
		t.Errorf("oversized (>16 KiB) input leaked to PTY child!")
	}

	// 4. Put child into sleep and send raw Ctrl+C (\x03).
	sendAttachFrame(t, conn, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("WAIT_INT\r")),
	})
	_, _ = readOutputUntil(t, conn, r, "ECHO:WAIT_INT", 5*time.Second)
	time.Sleep(100 * time.Millisecond)

	sendAttachFrame(t, conn, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte{0x03}),
	})
	_, _ = readOutputUntil(t, conn, r, "GOT_SIGINT_OK", 5*time.Second)

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for launcher exit after Ctrl+C")
	}
}

// TestAG23_Attach_Resize_Valid_And_BoundaryClamping tests resize frames across valid dimensions
// and out-of-bounds values (cols outside 20..500, rows outside 5..200, zero/negative).
func TestAG23_Attach_Resize_Valid_And_BoundaryClamping(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag23-rsz-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
printf 'RSZ_READY\n'
while IFS= read -r cmd; do
  if [ "$cmd" = "SIZE" ]; then
    printf 'DIM:%s\n' "$(stty size)"
  elif [ "$cmd" = "QUIT" ]; then
    exit 0
  fi
done
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	conn, r, first := dialAttach(t, sess.ControlSocketPath)
	defer conn.Close()
	if first.Type != "ready" {
		t.Fatalf("want ready, got %+v", first)
	}
	_, _ = readOutputUntil(t, conn, r, "RSZ_READY", 5*time.Second)

	querySize := func(tag string) string {
		t.Helper()
		sendAttachFrame(t, conn, map[string]any{
			"type": "input",
			"data": base64.StdEncoding.EncodeToString([]byte("SIZE\r")),
		})
		out, _ := readOutputUntil(t, conn, r, "DIM:", 5*time.Second)
		idx := strings.LastIndex(out, "DIM:")
		rest := out[idx+4:]
		if nl := strings.IndexAny(rest, "\r\n"); nl >= 0 {
			rest = rest[:nl]
		}
		return strings.TrimSpace(rest)
	}

	// Valid resize: 111 cols x 37 rows -> stty size prints "<rows> <cols>" = "37 111"
	sendAttachFrame(t, conn, map[string]any{"type": "resize", "cols": 111, "rows": 37})
	time.Sleep(80 * time.Millisecond)
	if got := querySize("valid"); got != "37 111" {
		t.Errorf("valid resize (111x37): stty size want '37 111', got %q", got)
	}

	// Below minimum: cols=3, rows=1 -> must be clamped to [20..500] x [5..200] (i.e., "5 20") or rejected (staying valid >=20x5)
	sendAttachFrame(t, conn, map[string]any{"type": "resize", "cols": 3, "rows": 1})
	time.Sleep(80 * time.Millisecond)
	if got := querySize("below_min"); got != "5 20" && got != "37 111" {
		t.Errorf("below-min resize (3x1): want clamped '5 20' or rejected '37 111', got %q", got)
	}

	// Above maximum: cols=9999, rows=9999 -> must be clamped to "200 500" or rejected
	sendAttachFrame(t, conn, map[string]any{"type": "resize", "cols": 9999, "rows": 9999})
	time.Sleep(80 * time.Millisecond)
	if got := querySize("above_max"); got != "200 500" && got != "5 20" && got != "37 111" {
		t.Errorf("above-max resize (9999x9999): want clamped '200 500' or rejected, got %q", got)
	}

	// Zero / negative dimensions must NOT set 0x0 or panic
	sendAttachFrame(t, conn, map[string]any{"type": "resize", "cols": 0, "rows": -5})
	time.Sleep(80 * time.Millisecond)
	if got := querySize("zero_neg"); got == "0 0" || strings.HasPrefix(got, "0 ") || strings.HasSuffix(got, " 0") {
		t.Errorf("zero/negative resize corrupted PTY winsize to %q", got)
	}

	sendAttachFrame(t, conn, map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("QUIT\r")),
	})
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for launcher exit")
	}
}

// TestAG23_Attach_Max8Clients_SlowConsumerNonBlocking_And_BackwardCompat verifies:
// - Up to 8 simultaneous attach subscribers succeed and all receive fan-out
// - 9th attach subscriber receives too_many_clients error
// - Disconnecting one frees the slot for a new subscriber
// - Slow subscriber that never reads is dropped without blocking fast subscribers or launcher stdout
// - Existing single-shot tail & prompt continue to work concurrently while attach clients are open
func TestAG23_Attach_Max8Clients_SlowConsumerNonBlocking_And_BackwardCompat(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag23-fan-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
printf 'FAN_READY\n'
while IFS= read -r cmd; do
  if [ "$cmd" = "PING" ]; then
    printf 'PONG_ALL\n'
  elif [ "$cmd" = "FLOOD" ]; then
    i=0
    while [ "$i" -lt 300 ]; do
      printf 'CHUNK_%04d_0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ\n' "$i"
      i=$((i + 1))
    done
    printf 'FLOOD_DONE\n'
  elif [ "$cmd" = "BYE" ]; then
    exit 0
  fi
done
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	_ = waitForTailMarker(t, sess.ControlSocketPath, "FAN_READY", 20)

	// Open 8 concurrent subscribers
	type sub struct {
		conn net.Conn
		r    *bufio.Reader
	}
	subs := make([]sub, 0, 8)
	for i := 0; i < 8; i++ {
		c, r, first := dialAttach(t, sess.ControlSocketPath)
		if first.Type != "ready" {
			t.Fatalf("subscriber #%d want ready, got %+v", i, first)
		}
		subs = append(subs, sub{conn: c, r: r})
	}
	defer func() {
		for _, s := range subs {
			_ = s.conn.Close()
		}
	}()

	// 9th subscriber MUST be rejected with too_many_clients
	c9, _, f9 := dialAttach(t, sess.ControlSocketPath)
	_ = c9.Close()
	if f9.Type == "ready" {
		t.Fatalf("9th attach subscriber MUST be rejected, got ready: %+v", f9)
	}
	if !strings.Contains(f9.Error, "too_many_clients") && f9.Reason != "too_many_clients" {
		t.Errorf("9th attach subscriber want too_many_clients error, got %+v", f9)
	}

	// Backward compatibility: prompt and tail must still work while 8 attach clients are connected!
	sendSocketPrompt(t, sess.ControlSocketPath, "PING")
	_ = waitForTailMarker(t, sess.ControlSocketPath, "PONG_ALL", 20)

	// Verify all 8 subscribers received PONG_ALL fan-out concurrently (-race safe)
	var wg sync.WaitGroup
	for i := range subs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = readOutputUntil(t, subs[idx].conn, subs[idx].r, "PONG_ALL", 5*time.Second)
		}(i)
	}
	wg.Wait()

	// Close subscriber #7 and verify slot is freed for a new subscriber
	_ = subs[7].conn.Close()
	time.Sleep(100 * time.Millisecond)
	replacementConn, replacementR, firstRep := dialAttach(t, sess.ControlSocketPath)
	if firstRep.Type != "ready" {
		t.Fatalf("after closing 1 of 8, replacement attach want ready, got %+v", firstRep)
	}
	subs[7] = sub{conn: replacementConn, r: replacementR}

	// Close subscribers 2..7 so we have 1 fast (subs[0]) + 1 slow (subs[1], never reads)
	for i := 2; i < 8; i++ {
		_ = subs[i].conn.Close()
	}

	// Trigger flood; subs[1] never reads. Fast subs[0] and launcher MUST NOT block!
	// Generate >80 distinct chunks spaced slightly so the kernel PTY emits >64 reads (exceeding hub channel cap 64).
	sendSocketPrompt(t, sess.ControlSocketPath, "FLOOD")
	_, _ = readOutputUntil(t, subs[0].conn, subs[0].r, "FLOOD_DONE", 5*time.Second)

	// Clean shutdown via prompt
	sendSocketPrompt(t, sess.ControlSocketPath, "BYE")
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for launcher exit (possible slow-consumer deadlock)")
	}
}

// TestAG23_Attach_AbruptDisconnectSlotLeak_And_HostSIGWINCH verifies:
// - 10 sequential abrupt client disconnects never leak subscriber slots (limit is 8)
// - Host TTY SIGWINCH broadcasts a {"type":"size","cols":...,"rows":...} frame to attached subscribers
func TestAG23_Attach_AbruptDisconnectSlotLeak_And_HostSIGWINCH(t *testing.T) {
	isolateLauncherEnv(t)

	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("pty.Open unavailable: %v", err)
	}
	go func() { _, _ = io.Copy(io.Discard, ptmx) }()
	origStdin := os.Stdin
	os.Stdin = tty
	t.Cleanup(func() {
		os.Stdin = origStdin
		_ = tty.Close()
		_ = ptmx.Close()
	})
	_ = pty.Setsize(ptmx, &pty.Winsize{Cols: 80, Rows: 24})

	sessDir := newShortSessDir(t, "gl-ag23-win-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, tty, &stderr)

	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", `stty -echo 2>/dev/null || true; printf 'WINCH_READY\n'; IFS= read -r _`})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	_ = waitForTailMarker(t, sess.ControlSocketPath, "WINCH_READY", 20)

	// 1. Abruptly connect and close 10 clients sequentially (exceeds max 8 if slots leak!)
	for i := 0; i < 10; i++ {
		c, _, first := dialAttach(t, sess.ControlSocketPath)
		if first.Type != "ready" {
			_ = c.Close()
			t.Fatalf("sequential attach #%d failed (possible slot leak): %+v", i, first)
		}
		_ = c.Close()
		time.Sleep(20 * time.Millisecond)
	}

	// 2. Attach subscriber and trigger host TTY resize + SIGWINCH
	conn, r, first := dialAttach(t, sess.ControlSocketPath)
	defer conn.Close()
	if first.Type != "ready" {
		t.Fatalf("want ready, got %+v", first)
	}

	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 132, Rows: 44}); err != nil {
		t.Fatalf("pty.Setsize host: %v", err)
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGWINCH); err != nil {
		t.Fatalf("kill SIGWINCH: %v", err)
	}

	gotSize := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f, err := readAttachFrame(conn, r, time.Until(deadline))
		if err != nil {
			t.Fatalf("waiting for SIGWINCH size frame failed: %v", err)
		}
		if f.Type == "size" && f.Cols == 132 && f.Rows == 44 {
			gotSize = true
			break
		}
	}
	if !gotSize {
		t.Errorf("expected size(132x44) frame after host SIGWINCH")
	}

	sendSocketPrompt(t, sess.ControlSocketPath, "exit")
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for launcher exit")
	}
}
