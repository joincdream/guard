package launcher_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"guard/internal/adapters/launcher"
	"guard/internal/core"
	"guard/internal/hub/session"
)

type tailWireResp struct {
	OK        bool     `json:"ok"`
	Error     string   `json:"error,omitempty"`
	Lines     []string `json:"lines,omitempty"`
	UpdatedAt string   `json:"updated_at,omitempty"`
}

func sendSocketRaw(t *testing.T, sockPath string, reqBytes []byte) []byte {
	t.Helper()
	conn, err := net.DialTimeout("unix", sockPath, 2*time.Second)
	if err != nil {
		t.Fatalf("Dial unix %s: %v", sockPath, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))

	if _, err := conn.Write(reqBytes); err != nil {
		t.Fatalf("Write socket request: %v", err)
	}
	line, err := bufio.NewReaderSize(conn, 128*1024).ReadBytes('\n')
	if err != nil {
		t.Fatalf("Read socket response: %v", err)
	}
	return line
}

func sendSocketTail(t *testing.T, sockPath string, lines int) (tailWireResp, int) {
	t.Helper()
	payload, err := json.Marshal(struct {
		Type  string `json:"type"`
		Lines int    `json:"lines"`
	}{
		Type:  "tail",
		Lines: lines,
	})
	if err != nil {
		t.Fatalf("Marshal tail payload: %v", err)
	}
	payload = append(payload, '\n')
	raw := sendSocketRaw(t, sockPath, payload)
	var resp tailWireResp
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("Unmarshal tail response (%d bytes): %v; raw=%q", len(raw), err, string(raw))
	}
	return resp, len(raw)
}

func waitForTailMarker(t *testing.T, sockPath, marker string, lines int) tailWireResp {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last tailWireResp
	for time.Now().Before(deadline) {
		resp, _ := sendSocketTail(t, sockPath, lines)
		last = resp
		if resp.OK {
			for _, ln := range resp.Lines {
				if strings.Contains(ln, marker) {
					return resp
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for marker %q in tail output; last=%+v", marker, last)
	return last
}

// TestAG22_PTYOutput_ANSI_CR_Backspace_Tab_UTF8_And_BlankCollapse tests the PTY ring buffer
// end-to-end through launcher.Run and the Unix control socket "tail" protocol against
// nasty ANSI CSI/OSC/ESC sequences, standalone \r overwrites vs \r\n preservation,
// UTF-8 rune-safe backspace, tab expansion, control char stripping, and blank-line collapsing.
func TestAG22_PTYOutput_ANSI_CR_Backspace_Tab_UTF8_And_BlankCollapse(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-ansi-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	// Child emits tricky PTY output then blocks waiting for one stdin line so we can query tail before exit.
	// Using stty raw -echo prevents the PTY line discipline from transforming \n or echoing our sentinel.
	script := `
stty -echo 2>/dev/null || true
printf '\033[31;1mRED\033[0m \033[?25lPLAIN\033[?25h\n'
printf '\033]0;Window Title\007\033]8;;https://example.com\033\\LINK\033]8;;\033\\\033M\n'
printf 'Step1\r\nStep2\r\n'
printf 'LONG_SPINNER_TEXT_12345\rSHORT\n'
printf 'abc\bd\n'
printf '\b\b가나다\b라\n'
printf '\tINDENTED\x00\x01\x07\x0b\x0c\x1f\x7fEND\n'
printf 'BEFORE_BLANKS\n\n\n\nAFTER_BLANKS\n\n\n'
printf 'MARKER_DONE_1\n'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	resp := waitForTailMarker(t, sess.ControlSocketPath, "MARKER_DONE_1", 50)

	// Unblock child and wait for clean exit
	sendSocketPrompt(t, sess.ControlSocketPath, "bye")
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for child exit")
	}

	if resp.UpdatedAt == "" {
		t.Errorf("expected non-empty updated_at RFC3339 timestamp")
	} else if _, err := time.Parse(time.RFC3339Nano, resp.UpdatedAt); err != nil {
		t.Errorf("updated_at %q is not valid RFC3339: %v", resp.UpdatedAt, err)
	}

	joined := strings.Join(resp.Lines, "\n")
	for _, ln := range resp.Lines {
		if !utf8.ValidString(ln) {
			t.Errorf("invalid UTF-8 line returned from tail: %q", ln)
		}
		if strings.ContainsRune(ln, '\x1b') {
			t.Errorf("raw ESC leaked into sanitized line: %q", ln)
		}
		for _, r := range ln {
			if r <= 0x1f || r == 0x7f {
				t.Errorf("control char 0x%02x leaked into line: %q", r, ln)
			}
		}
	}

	if !strings.Contains(joined, "RED PLAIN") {
		t.Errorf("expected ANSI CSI stripped to 'RED PLAIN', got lines=%q", resp.Lines)
	}
	if !strings.Contains(joined, "LINK") || strings.Contains(joined, "Window Title") || strings.Contains(joined, "https://example.com") {
		t.Errorf("expected OSC BEL and ST sequences stripped leaving 'LINK', got lines=%q", resp.Lines)
	}
	if !strings.Contains(joined, "Step1") || !strings.Contains(joined, "Step2") {
		t.Errorf("expected \\r\\n lines preserved ('Step1' and 'Step2'), got lines=%q", resp.Lines)
	}
	// Standalone \r MUST reset line buffer to index 0 so shorter replacement doesn't leave old tail chars!
	if strings.Contains(joined, "LONG_SPINNER") || strings.Contains(joined, "SPINNER_TEXT") {
		t.Errorf("standalone \\r overwrite leaked previous prefix characters: %q", resp.Lines)
	}
	if !strings.Contains(joined, "SHORT") {
		t.Errorf("expected 'SHORT' after standalone \\r overwrite, got lines=%q", resp.Lines)
	}
	// Backspace on ASCII and multi-byte Korean runes
	if !strings.Contains(joined, "abd") {
		t.Errorf("expected ASCII backspace 'abc\\bd' -> 'abd', got lines=%q", resp.Lines)
	}
	if !strings.Contains(joined, "가나라") {
		t.Errorf("expected UTF-8 rune backspace '가나다\\b라' -> '가나라', got lines=%q", resp.Lines)
	}
	// Tab -> 2 spaces & control chars removed
	if !strings.Contains(joined, "  INDENTEDEND") {
		t.Errorf("expected tab->2 spaces & control chars stripped ('  INDENTEDEND'), got lines=%q", resp.Lines)
	}
	// Consecutive blank lines collapsed to at most 1
	blankRun := 0
	for _, ln := range resp.Lines {
		if ln == "" {
			blankRun++
			if blankRun > 1 {
				t.Errorf("consecutive blank lines were not collapsed to 1: %q", resp.Lines)
				break
			}
		} else {
			blankRun = 0
		}
	}
	if len(resp.Lines) > 0 && resp.Lines[len(resp.Lines)-1] == "" {
		t.Errorf("trailing blank lines were not trimmed: %q", resp.Lines)
	}
}

// TestAG22_PTYOutput_RingBufferCap_RuneCap_64KBCap_And_Concurrency hammers the ring buffer
// and control socket with >200 lines, >1024-rune UTF-8 lines, >64KB tail responses,
// clamping edge cases (lines=0, -5, 500), malformed requests, and concurrent tail+prompt calls.
func TestAG22_PTYOutput_RingBufferCap_RuneCap_64KBCap_And_Concurrency(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-cap-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	// Emit:
	// 1) 130 normal lines (L001..L130)
	// 2) 1 huge UTF-8 line (1400 Korean runes '한') -> must cap <= 1024 runes with valid UTF-8
	// 3) 90 lines of 850 ASCII bytes each (>76KB total) -> tests 200-line ring + 64KB response cap
	// 4) Final marker line
	script := `
stty -echo 2>/dev/null || true
i=1
while [ $i -le 130 ]; do
  printf 'L%03d\n' "$i"
  i=$((i + 1))
done
python3 -c 'print("한" * 1400)' 2>/dev/null || awk 'BEGIN{for(i=0;i<1400;i++) printf "한"; print ""}'
j=1
while [ $j -le 90 ]; do
  printf 'BIG_%03d_%0850d\n' "$j" 0
  j=$((j + 1))
done
printf 'FINAL_CAP_MARKER\n'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	_ = waitForTailMarker(t, sess.ControlSocketPath, "FINAL_CAP_MARKER", 10)

	// 1. lines <= 0 defaults to 20
	respZero, _ := sendSocketTail(t, sess.ControlSocketPath, 0)
	if !respZero.OK || len(respZero.Lines) == 0 || len(respZero.Lines) > 20 {
		t.Errorf("lines=0 want default <=20 non-empty lines, got ok=%v len=%d", respZero.OK, len(respZero.Lines))
	}
	respNeg, _ := sendSocketTail(t, sess.ControlSocketPath, -7)
	if !respNeg.OK || len(respNeg.Lines) == 0 || len(respNeg.Lines) > 20 {
		t.Errorf("lines=-7 want default <=20 non-empty lines, got ok=%v len=%d", respNeg.OK, len(respNeg.Lines))
	}

	// 2. lines=500 clamped to <=100 AND wire response <= 64KB (65536 bytes), keeping NEWEST lines!
	respHuge, rawLen := sendSocketTail(t, sess.ControlSocketPath, 500)
	if !respHuge.OK {
		t.Fatalf("lines=500 failed: %+v", respHuge)
	}
	if len(respHuge.Lines) > 100 {
		t.Errorf("lines=500 must clamp to <=100 lines, got %d", len(respHuge.Lines))
	}
	if rawLen > 65536 {
		t.Errorf("tail wire response exceeded 64KB cap: got %d bytes", rawLen)
	}
	if len(respHuge.Lines) == 0 || respHuge.Lines[len(respHuge.Lines)-1] != "FINAL_CAP_MARKER" {
		t.Errorf("64KB truncation must keep newest lines (FINAL_CAP_MARKER at tail), got last=%q", respHuge.Lines[len(respHuge.Lines)-1])
	}
	for idx, ln := range respHuge.Lines {
		if rc := utf8.RuneCountInString(ln); rc > 1024 {
			t.Errorf("line[%d] exceeded 1024-rune cap: %d runes", idx, rc)
		}
		if !utf8.ValidString(ln) {
			t.Errorf("line[%d] contains invalid UTF-8 after cap", idx)
		}
	}

	// 3. Unknown type & malformed JSON must return ok=false cleanly without crashing control socket
	badTypeRaw := sendSocketRaw(t, sess.ControlSocketPath, []byte(`{"type":"exec","cmd":"id"}`+"\n"))
	var badTypeResp tailWireResp
	if err := json.Unmarshal(badTypeRaw, &badTypeResp); err != nil || badTypeResp.OK {
		t.Errorf("unknown type want ok=false JSON, got err=%v resp=%+v", err, badTypeResp)
	}
	badJSONRaw := sendSocketRaw(t, sess.ControlSocketPath, []byte("{not-json\n"))
	var badJSONResp tailWireResp
	if err := json.Unmarshal(badJSONRaw, &badJSONResp); err != nil || badJSONResp.OK {
		t.Errorf("malformed JSON want ok=false JSON, got err=%v resp=%+v", err, badJSONResp)
	}

	// 4. Concurrent tail polling while child is alive + prompt to finish (-race test)
	var wg sync.WaitGroup
	for k := 0; k < 6; k++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			r, sz := sendSocketTail(t, sess.ControlSocketPath, 10+n)
			if !r.OK || sz > 65536 {
				t.Errorf("concurrent tail[%d] failed: ok=%v sz=%d err=%q", n, r.OK, sz, r.Error)
			}
		}(k)
	}
	wg.Wait()

	sendSocketPrompt(t, sess.ControlSocketPath, "done")
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("launcher.Run exit=%d stderr=%q", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for child exit")
	}
}

// TestAG22_PTYOutput_SingleLine1024RuneUTF8Cap explicitly verifies a >1024-rune UTF-8 line
// is visible in tail and truncated cleanly on a rune boundary without UTF-8 corruption.
func TestAG22_PTYOutput_SingleLine1024RuneUTF8Cap(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-utf8-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	// Emit a 1300-rune Korean line (3900 bytes) + marker
	longKorean := strings.Repeat("가", 1300)
	t.Setenv("LONG_KOREAN", longKorean)
	script := `
stty -echo 2>/dev/null || true
printf '%s\n' "$LONG_KOREAN"
printf 'UTF8_CAP_DONE\n'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	resp := waitForTailMarker(t, sess.ControlSocketPath, "UTF8_CAP_DONE", 20)
	sendSocketPrompt(t, sess.ControlSocketPath, "exit")
	<-done

	foundLong := false
	for _, ln := range resp.Lines {
		if strings.HasPrefix(ln, "가가가가") {
			foundLong = true
			if !utf8.ValidString(ln) {
				t.Errorf("truncated Korean line is invalid UTF-8!")
			}
			rc := utf8.RuneCountInString(ln)
			if rc != 1024 {
				t.Errorf("expected Korean line capped at exactly 1024 runes, got %d", rc)
			}
		}
	}
	if !foundLong {
		t.Errorf("expected capped Korean line in tail output, got %v", resp.Lines)
	}
}

// TestAG22_PTYOutput_PartialLineWithoutTrailingNewline verifies that an interactive prompt
// written without a trailing \n is still captured by tail.
func TestAG22_PTYOutput_PartialLineWithoutTrailingNewline(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-part-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
printf 'Ready line\n'
printf 'PROMPT_NO_NEWLINE> '
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	resp := waitForTailMarker(t, sess.ControlSocketPath, "PROMPT_NO_NEWLINE>", 20)
	sendSocketPrompt(t, sess.ControlSocketPath, "go")
	<-done

	if len(resp.Lines) < 2 {
		t.Fatalf("expected at least 2 lines including partial line, got %q", resp.Lines)
	}
	last := resp.Lines[len(resp.Lines)-1]
	if !strings.Contains(last, "PROMPT_NO_NEWLINE>") {
		t.Errorf("expected partial line as last tail entry, got %q (all=%q)", last, resp.Lines)
	}
	_ = fmt.Sprintf("verified %d lines", len(resp.Lines))
}

// TestAG22_PTYOutput_SplitUTF8AndSplitANSI verifies multi-byte UTF-8 runes and ANSI CSI
// sequences fragmented 1 byte per write across PTY reads are reassembled cleanly.
func TestAG22_PTYOutput_SplitUTF8AndSplitANSI(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-split-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	// Write ANSI + Korean + 4-byte emoji 1 byte at a time with flush + tiny sleep.
	script := `
stty -echo 2>/dev/null || true
python3 -c '
import sys, time
data = b"\x1b[32;1m" + "한글🚀OK".encode("utf-8") + b"\x1b[0m\nSPLIT_END\n"
for b in data:
    sys.stdout.buffer.write(bytes([b]))
    sys.stdout.buffer.flush()
    time.sleep(0.002)
'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	resp := waitForTailMarker(t, sess.ControlSocketPath, "SPLIT_END", 20)
	sendSocketPrompt(t, sess.ControlSocketPath, "done")
	<-done

	joined := strings.Join(resp.Lines, "\n")
	if !strings.Contains(joined, "한글🚀OK") {
		t.Errorf("split UTF-8 / ANSI sequence corrupted; want '한글🚀OK', got lines=%q", resp.Lines)
	}
	if strings.Contains(joined, "\uFFFD") || strings.Contains(joined, "\x1b") {
		t.Errorf("replacement char or ESC leaked in split UTF-8 test: %q", resp.Lines)
	}
}

// TestAG22_PTYOutput_SplitCRLF_AcrossWrites verifies that a \r\n sequence split across
// two separate PTY writes ("\r" at end of chunk 1, "\n" at start of chunk 2) preserves
// the line content and does NOT treat the trailing \r as a destructive standalone overwrite!
func TestAG22_PTYOutput_SplitCRLF_AcrossWrites(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-crlf-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
python3 -c '
import sys, time
sys.stdout.buffer.write(b"PRESERVE_ME\r")
sys.stdout.buffer.flush()
time.sleep(0.03)
sys.stdout.buffer.write(b"\nAFTER_SPLIT_CRLF\n")
sys.stdout.buffer.flush()
'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	resp := waitForTailMarker(t, sess.ControlSocketPath, "AFTER_SPLIT_CRLF", 20)
	sendSocketPrompt(t, sess.ControlSocketPath, "done")
	<-done

	joined := strings.Join(resp.Lines, "\n")
	if !strings.Contains(joined, "PRESERVE_ME") {
		t.Errorf("split \\r\\n across PTY writes destroyed preceding line! want 'PRESERVE_ME', got lines=%q", resp.Lines)
	}
}

// TestAG22_PTYOutput_UnterminatedOSC_DoesNotBlindBufferForever verifies that a malformed
// or unterminated OSC sequence (\x1b]0;... without BEL or ST) does NOT permanently trap
// the ANSI parser and swallow all subsequent PTY output lines.
func TestAG22_PTYOutput_UnterminatedOSC_DoesNotBlindBufferForever(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-osc-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
printf 'BEFORE_BAD_OSC\n'
printf '\033]0;unterminated-osc-without-bel-or-st\n'
printf 'AFTER_BAD_OSC_LINE_1\n'
printf '\033]0;osc-esc-then-nl\033\n'
printf 'AFTER_OSC_ESC_NL\n'
printf '\033]0;osc-can-abort\030AFTER_OSC_CAN\n'
printf 'AFTER_BAD_OSC_MARKER\n'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)

	// Poll up to 1.5s to see if AFTER_BAD_OSC_MARKER ever appears (if trapped in OSC state it won't!)
	deadline := time.Now().Add(1500 * time.Millisecond)
	var last tailWireResp
	found := false
	for time.Now().Before(deadline) {
		resp, _ := sendSocketTail(t, sess.ControlSocketPath, 20)
		last = resp
		for _, ln := range resp.Lines {
			if strings.Contains(ln, "AFTER_BAD_OSC_MARKER") {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	sendSocketPrompt(t, sess.ControlSocketPath, "done")
	<-done

	if !found {
		t.Errorf("2ND-ORDER BUG: unterminated OSC sequence trapped ANSI parser and swallowed subsequent output! lines=%q", last.Lines)
	}
	joined := strings.Join(last.Lines, "\n")
	if !strings.Contains(joined, "AFTER_OSC_ESC_NL") || !strings.Contains(joined, "AFTER_OSC_CAN") {
		t.Errorf("3RD-ORDER BUG: OSC ESC+newline or CAN abort failed to recover! lines=%q", last.Lines)
	}
}

// TestAG22_PTYOutput_UnterminatedCSI_DoesNotBlindBufferForever verifies that a malformed
// CSI sequence without a final byte (\x1b[999;888\n) does not trap the ANSI parser.
func TestAG22_PTYOutput_UnterminatedCSI_DoesNotBlindBufferForever(t *testing.T) {
	isolateLauncherEnv(t)
	hostTTY := withMockHostTTY(t)

	sessDir := newShortSessDir(t, "gl-ag22-csi-")
	ws := t.TempDir()
	mgr := session.NewManager(sessDir)

	var stderr bytes.Buffer
	l := launcher.New(mgr, hostTTY, &stderr)

	script := `
stty -echo 2>/dev/null || true
printf 'BEFORE_BAD_CSI\n'
printf '\033[31;1\n'
printf 'AFTER_BAD_CSI_MARKER\n'
IFS= read -r _
`
	done := make(chan int, 1)
	go func() {
		done <- l.Run(core.ModeDev, ws, []string{"sh", "-c", script})
	}()

	sess := waitForActiveSessionSocket(t, mgr, 5*time.Second)
	deadline := time.Now().Add(1500 * time.Millisecond)
	var last tailWireResp
	found := false
	for time.Now().Before(deadline) {
		resp, _ := sendSocketTail(t, sess.ControlSocketPath, 20)
		last = resp
		for _, ln := range resp.Lines {
			if strings.Contains(ln, "AFTER_BAD_CSI_MARKER") {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	sendSocketPrompt(t, sess.ControlSocketPath, "done")
	<-done

	if !found {
		t.Errorf("2ND-ORDER BUG: unterminated CSI sequence trapped ANSI parser! lines=%q", last.Lines)
	}
}
