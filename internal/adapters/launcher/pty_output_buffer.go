package launcher

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ptyBufferMaxLines     = 200
	ptyBufferMaxLineRunes = 1024
	ptyBufferDefaultTail  = 20
	ptyBufferMaxTail      = 100
	ptyMaxCSILen          = 256
	ptyMaxOSCLen          = 1024
)

type ansiParseState uint8

const (
	ansiStateNormal ansiParseState = iota
	ansiStateESC
	ansiStateESCCharset
	ansiStateCSI
	ansiStateOSC
	ansiStateOSCEsc
)

// ptyOutputBuffer captures PTY stdout in a thread-safe bounded ring buffer,
// stripping ANSI escape sequences and resolving carriage-return overwrites.
type ptyOutputBuffer struct {
	mu          sync.Mutex
	lines       [ptyBufferMaxLines]string
	head        int // next write index
	count       int // number of valid lines in ring (<= ptyBufferMaxLines)
	curLine     []rune
	pendingCR   bool
	state       ansiParseState
	seqLen      int
	utf8Pending []byte
	updatedAt   time.Time
}

func newPTYOutputBuffer() *ptyOutputBuffer {
	return &ptyOutputBuffer{
		curLine:     make([]rune, 0, 128),
		utf8Pending: make([]byte, 0, utf8.UTFMax),
	}
}

// Write implements io.Writer. It never returns an error so wrapping l.stdout via io.MultiWriter
// cannot disrupt or stall terminal output.
func (b *ptyOutputBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.updatedAt = time.Now().UTC()

	for _, ch := range p {
		b.consumeByte(ch)
	}
	return len(p), nil
}

func (b *ptyOutputBuffer) consumeByte(ch byte) {
	if len(b.utf8Pending) > 0 && b.consumePendingUTF8(ch) {
		return
	}

	switch b.state {
	case ansiStateESC:
		b.handleESC(ch)
	case ansiStateESCCharset:
		b.state = ansiStateNormal
	case ansiStateCSI:
		b.handleCSI(ch)
	case ansiStateOSC:
		b.handleOSC(ch)
	case ansiStateOSCEsc:
		b.handleOSCEsc(ch)
	default:
		b.consumeNormalByte(ch)
	}
}

func (b *ptyOutputBuffer) consumePendingUTF8(ch byte) bool {
	if ch < 0x80 {
		b.utf8Pending = b.utf8Pending[:0]
		return false
	}
	b.utf8Pending = append(b.utf8Pending, ch)
	if utf8.FullRune(b.utf8Pending) {
		r, _ := utf8.DecodeRune(b.utf8Pending)
		b.utf8Pending = b.utf8Pending[:0]
		if r != utf8.RuneError {
			b.appendRune(r)
		}
	} else if len(b.utf8Pending) >= utf8.UTFMax {
		b.utf8Pending = b.utf8Pending[:0]
	}
	return true
}

func (b *ptyOutputBuffer) consumeNormalByte(ch byte) {
	if ch == 0x1b {
		b.state = ansiStateESC
		b.seqLen = 0
		return
	}
	if ch >= 0x80 {
		b.utf8Pending = append(b.utf8Pending[:0], ch)
		return
	}

	switch ch {
	case '\n':
		b.commitCurrentLine()
		b.pendingCR = false
	case '\r':
		b.pendingCR = true
	case '\b':
		b.handleBackspace()
	case '\t':
		b.appendRune(' ')
		b.appendRune(' ')
	default:
		if ch >= 0x20 && ch != 0x7f {
			b.appendRune(rune(ch))
		}
	}
}

func (b *ptyOutputBuffer) handleBackspace() {
	if b.pendingCR {
		b.curLine = b.curLine[:0]
		b.pendingCR = false
	}
	if len(b.curLine) > 0 {
		b.curLine = b.curLine[:len(b.curLine)-1]
	}
}

func (b *ptyOutputBuffer) handleESC(ch byte) {
	switch ch {
	case '[':
		b.state = ansiStateCSI
		b.seqLen = 0
	case ']':
		b.state = ansiStateOSC
		b.seqLen = 0
	case '(', ')', '*', '+':
		b.state = ansiStateESCCharset
	default:
		b.state = ansiStateNormal
	}
}

func (b *ptyOutputBuffer) handleCSI(ch byte) {
	b.seqLen++
	if ch >= 0x40 && ch <= 0x7e {
		b.state = ansiStateNormal
		b.seqLen = 0
		return
	}
	if (ch >= 0x20 && ch <= 0x3f) && b.seqLen <= ptyMaxCSILen {
		return
	}
	b.state = ansiStateNormal
	b.seqLen = 0
}

func (b *ptyOutputBuffer) handleOSC(ch byte) {
	switch ch {
	case 0x07:
		b.state = ansiStateNormal
		b.seqLen = 0
	case 0x1b:
		b.state = ansiStateOSCEsc
	case '\n', '\r':
		b.state = ansiStateNormal
		b.seqLen = 0
		b.consumeNormalByte(ch)
	case 0x18, 0x1a:
		b.state = ansiStateNormal
		b.seqLen = 0
	default:
		b.seqLen++
		if b.seqLen > ptyMaxOSCLen {
			b.state = ansiStateNormal
			b.seqLen = 0
		}
	}
}

func (b *ptyOutputBuffer) handleOSCEsc(ch byte) {
	switch ch {
	case '\\', 0x07, 0x18, 0x1a:
		b.state = ansiStateNormal
		b.seqLen = 0
	case '\n', '\r':
		b.state = ansiStateNormal
		b.seqLen = 0
		b.consumeNormalByte(ch)
	case 0x1b:
		b.state = ansiStateOSCEsc
	default:
		b.state = ansiStateOSC
		b.seqLen++
		if b.seqLen > ptyMaxOSCLen {
			b.state = ansiStateNormal
			b.seqLen = 0
		}
	}
}

func (b *ptyOutputBuffer) appendRune(r rune) {
	if b.pendingCR {
		b.curLine = b.curLine[:0]
		b.pendingCR = false
	}
	if len(b.curLine) >= ptyBufferMaxLineRunes {
		return
	}
	b.curLine = append(b.curLine, r)
}

func (b *ptyOutputBuffer) commitCurrentLine() {
	b.lines[b.head] = string(b.curLine)
	b.head = (b.head + 1) % ptyBufferMaxLines
	if b.count < ptyBufferMaxLines {
		b.count++
	}
	b.curLine = b.curLine[:0]
}

// Tail returns up to n latest sanitized output lines (clamped to 1..100, default 20)
// with consecutive blank lines collapsed to a single blank line and trailing blank lines removed.
func (b *ptyOutputBuffer) Tail(n int) ([]string, time.Time) {
	if n <= 0 {
		n = ptyBufferDefaultTail
	}
	if n > ptyBufferMaxTail {
		n = ptyBufferMaxTail
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	raw := make([]string, 0, b.count+1)
	start := (b.head - b.count + ptyBufferMaxLines) % ptyBufferMaxLines
	for i := 0; i < b.count; i++ {
		raw = append(raw, b.lines[(start+i)%ptyBufferMaxLines])
	}
	if len(b.curLine) > 0 {
		raw = append(raw, string(b.curLine))
	}

	collapsed := make([]string, 0, len(raw))
	prevBlank := false
	for _, line := range raw {
		if strings.TrimSpace(line) == "" {
			if prevBlank {
				continue
			}
			collapsed = append(collapsed, "")
			prevBlank = true
			continue
		}
		collapsed = append(collapsed, line)
		prevBlank = false
	}

	for len(collapsed) > 0 && strings.TrimSpace(collapsed[len(collapsed)-1]) == "" {
		collapsed = collapsed[:len(collapsed)-1]
	}

	if len(collapsed) == 0 {
		return []string{}, b.updatedAt
	}
	if len(collapsed) > n {
		collapsed = collapsed[len(collapsed)-n:]
	}
	out := make([]string, len(collapsed))
	copy(out, collapsed)
	return out, b.updatedAt
}
