package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"guard/internal/core"
)

// ErrNoActiveSession is returned when no live session matches the requested mode and workspace.
var ErrNoActiveSession = errors.New("no active session found")

// Manager manages session JSON files in a dedicated directory with atomic writes and GC.
type Manager struct {
	dir     string
	isAlive func(int) bool
}

// DefaultDir returns the default session directory (~/.guard/sessions).
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "guard-sessions")
	}
	return filepath.Join(home, ".guard", "sessions")
}

// NewManager creates a Manager backed by dir. If dir is empty, DefaultDir() is used.
func NewManager(dir string) *Manager {
	if strings.TrimSpace(dir) == "" {
		dir = DefaultDir()
	}
	return &Manager{
		dir:     dir,
		isAlive: IsProcessAlive,
	}
}

// Dir returns the directory path where session files are stored.
func (m *Manager) Dir() string {
	return m.dir
}

// ShortID returns up to the first 8 characters of a session ID for compact display.
func ShortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// SessionPath returns the file path for the given session ID.
func (m *Manager) SessionPath(id string) string {
	return filepath.Join(m.dir, sanitizeID(id)+".json")
}

// SocketPath returns the Unix domain control socket path for the given session ID.
func (m *Manager) SocketPath(id string) string {
	return filepath.Join(m.dir, sanitizeID(id)+".sock")
}

func (m *Manager) lockPath(id string) string {
	return filepath.Join(m.dir, "."+sanitizeID(id)+".lock")
}

func (m *Manager) inboxPath(id string) string {
	return filepath.Join(m.dir, sanitizeID(id)+".inbox")
}

func (m *Manager) inboxLockPath(id string) string {
	return filepath.Join(m.dir, "."+sanitizeID(id)+".inbox.lock")
}

func (m *Manager) withSessionLock(id string, fn func() error) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("session ID is required")
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}
	f, err := os.OpenFile(m.lockPath(id), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open session lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return fmt.Errorf("acquire session lock: %w", err)
	}
	defer func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}()
	return fn()
}

// Create initializes timestamps/mode defaults and atomically persists a new session.
func (m *Manager) Create(sess *Session) error {
	if sess == nil || strings.TrimSpace(sess.ID) == "" {
		return errors.New("session ID is required")
	}
	now := time.Now()
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = now
	}
	sess.UpdatedAt = now
	sess.Mode = normalizeMode(sess.Mode)
	if strings.TrimSpace(sess.Workspace) != "" {
		sess.Workspace = NormalizeWorkspace(sess.Workspace)
	}
	if strings.TrimSpace(string(sess.ActivityState)) == "" {
		sess.ActivityState = ActivityIdle
	}
	if sess.Events == nil {
		sess.Events = []Event{}
	}
	return m.Save(sess)
}

// Save atomically writes the session JSON file using a temporary file and os.Rename.
func (m *Manager) Save(sess *Session) error {
	if sess == nil || strings.TrimSpace(sess.ID) == "" {
		return errors.New("session ID is required")
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}

	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal session: %w", err)
	}
	data = append(data, '\n')

	tmpFile, err := os.CreateTemp(m.dir, ".session-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp session file: %w", err)
	}
	tmpPath := tmpFile.Name()

	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp session file: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp session file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp session file: %w", err)
	}

	targetPath := m.SessionPath(sess.ID)
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("atomic rename session file: %w", err)
	}
	cleanupTmp = false
	return nil
}

// Get reads and parses a single session by ID.
func (m *Manager) Get(id string) (*Session, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("session ID is required")
	}
	data, err := os.ReadFile(m.SessionPath(id))
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return nil, fmt.Errorf("unmarshal session %s: %w", id, err)
	}
	if sess.Events == nil {
		sess.Events = []Event{}
	}
	return &sess, nil
}

// Delete removes a session file, its control socket, inbox files, and lock files by ID.
// Missing files are treated as already deleted.
func (m *Manager) Delete(id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	err := os.Remove(m.SessionPath(id))
	_ = os.Remove(m.SocketPath(id))
	_ = os.Remove(m.lockPath(id))
	_ = os.Remove(m.inboxPath(id))
	_ = os.Remove(m.inboxLockPath(id))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// DeleteByWorkspace removes only sessions (and their control sockets, inbox files, and lock files)
// belonging to the given workspace. Returns an error if workspace is empty to prevent accidental global deletion.
func (m *Manager) DeleteByWorkspace(workspace string) (int, error) {
	if NormalizeWorkspace(workspace) == "" {
		return 0, errors.New("workspace is required")
	}
	sessions, err := m.List()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, sess := range sessions {
		if !SameWorkspace(sess.Workspace, workspace) {
			continue
		}
		if err := m.Delete(sess.ID); err == nil {
			removed++
		}
	}
	return removed, nil
}

// DeleteAll removes all session JSON files (and associated control socket, inbox, and lock files) from the directory and returns the count removed.
func (m *Manager) DeleteAll() (int, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}

	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if (strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".lock")) ||
			strings.HasSuffix(name, ".sock") ||
			strings.HasSuffix(name, ".inbox") {
			_ = os.Remove(filepath.Join(m.dir, name))
			continue
		}
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		if err := os.Remove(filepath.Join(m.dir, name)); err == nil {
			removed++
		}
	}
	return removed, nil
}

// List reads all valid session JSON files in the directory sorted by UpdatedAt descending.
// Corrupted JSON files are skipped so a single broken file never breaks the aggregator.
func (m *Manager) List() ([]*Session, error) {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Session{}, nil
		}
		return nil, err
	}

	sessions := make([]*Session, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.dir, entry.Name()))
		if err != nil {
			continue
		}
		var sess Session
		if err := json.Unmarshal(data, &sess); err != nil {
			continue
		}
		if sess.Events == nil {
			sess.Events = []Event{}
		}
		sessions = append(sessions, &sess)
	}

	sort.Slice(sessions, func(i, j int) bool {
		if sessions[i].UpdatedAt.Equal(sessions[j].UpdatedAt) {
			return sessions[i].ID < sessions[j].ID
		}
		return sessions[i].UpdatedAt.After(sessions[j].UpdatedAt)
	})

	return sessions, nil
}

// ListByWorkspace returns all valid sessions matching the given workspace.
// If workspace is empty, all sessions are returned via List().
func (m *Manager) ListByWorkspace(workspace string) ([]*Session, error) {
	if strings.TrimSpace(workspace) == "" {
		return m.List()
	}
	all, err := m.List()
	if err != nil {
		return nil, err
	}
	filtered := make([]*Session, 0, len(all))
	for _, sess := range all {
		if SameWorkspace(sess.Workspace, workspace) {
			filtered = append(filtered, sess)
		}
	}
	return filtered, nil
}

// UpdateMode atomically updates the mode of an existing session under an exclusive file lock.
func (m *Manager) UpdateMode(id string, mode string) (*Session, error) {
	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		sess.Mode = normalizeMode(mode)
		sess.UpdatedAt = time.Now()
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// ResetViolations resets ViolationCount to 0 for an existing session under an exclusive file lock.
func (m *Manager) ResetViolations(id string) (*Session, error) {
	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		sess.ViolationCount = 0
		sess.UpdatedAt = time.Now()
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// AppendEvent appends a tool evaluation event to the session, rotates Events to at most MaxEvents (50),
// increments ViolationCount on "deny", and atomically persists the updated session under an exclusive file lock.
func (m *Manager) AppendEvent(id string, ev Event) (*Session, error) {
	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		if ev.Timestamp.IsZero() {
			ev.Timestamp = time.Now()
		}
		ev.Decision = strings.ToLower(strings.TrimSpace(ev.Decision))
		ev.ToolCallID = strings.TrimSpace(ev.ToolCallID)
		ev.RuleName = strings.TrimSpace(ev.RuleName)

		if ev.ToolCallID != "" {
			for i := len(sess.Events) - 1; i >= 0; i-- {
				if sess.Events[i].ToolCallID == ev.ToolCallID {
					updated = sess
					return nil
				}
			}
		}

		if ev.RuleName == "session-paused" {
			if n := len(sess.Events); n > 0 && sess.Events[n-1].RuleName == "session-paused" {
				sess.Events[n-1].Timestamp = ev.Timestamp
				sess.Events[n-1].ToolCallID = ev.ToolCallID
				sess.Events[n-1].Tool = ev.Tool
				sess.Events[n-1].Target = ev.Target
				sess.Events[n-1].Reason = ev.Reason
			} else {
				sess.Events = append(sess.Events, ev)
				if len(sess.Events) > MaxEvents {
					sess.Events = sess.Events[len(sess.Events)-MaxEvents:]
				}
			}
			sess.LastActivityAt = ev.Timestamp
			sess.UpdatedAt = time.Now()
		} else {
			sess.Events = append(sess.Events, ev)
			if len(sess.Events) > MaxEvents {
				sess.Events = sess.Events[len(sess.Events)-MaxEvents:]
			}
			if ev.Decision == "deny" {
				sess.ViolationCount++
			}
			sess.ActivityState = ActivityWorking
			sess.CurrentTool = strings.TrimSpace(ev.Tool)
			sess.LastActivityAt = ev.Timestamp
			sess.UpdatedAt = time.Now()
		}

		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// SetActivity atomically updates ActivityState, CurrentTool, LastActivityAt, and UpdatedAt
// for an existing session under an exclusive file lock.
// When state is ActivityIdle, CurrentTool is always cleared.
func (m *Manager) SetActivity(id string, state ActivityState, currentTool string) (*Session, error) {
	normalized := ActivityState(strings.ToLower(strings.TrimSpace(string(state))))
	if normalized != ActivityWorking {
		normalized = ActivityIdle
	}

	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		now := time.Now()
		sess.ActivityState = normalized
		if normalized == ActivityIdle {
			sess.CurrentTool = ""
		} else {
			sess.CurrentTool = strings.TrimSpace(currentTool)
		}
		sess.LastActivityAt = now
		sess.UpdatedAt = now
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// UpdateScope atomically updates AllowedWritePaths for an existing session under an exclusive file lock.
func (m *Manager) UpdateScope(id string, paths []string) (*Session, error) {
	cleaned := make([]string, 0, len(paths))
	for _, p := range paths {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			return nil, errors.New("scope path must not be empty")
		}
		cleaned = append(cleaned, trimmed)
	}

	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		if len(cleaned) == 0 {
			sess.AllowedWritePaths = nil
		} else {
			sess.AllowedWritePaths = cleaned
		}
		sess.UpdatedAt = time.Now()
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// SetManualScope atomically sets or clears operator-controlled Scope Lock paths and ManualScopeLock.
// Non-empty paths lock ManualScopeLock=true; empty paths clear AllowedWritePaths and unlock ManualScopeLock=false.
func (m *Manager) SetManualScope(id string, paths []string) (*Session, error) {
	cleaned := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		trimmed := strings.TrimSpace(p)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		cleaned = append(cleaned, trimmed)
	}

	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		if len(cleaned) == 0 {
			sess.AllowedWritePaths = nil
			sess.ManualScopeLock = false
		} else {
			sess.AllowedWritePaths = cleaned
			sess.ManualScopeLock = true
		}
		sess.UpdatedAt = time.Now()
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// SetPaused atomically toggles the paused state of an existing session under an exclusive file lock.
func (m *Manager) SetPaused(id string, paused bool, reason string) (*Session, error) {
	var updated *Session
	err := m.withSessionLock(id, func() error {
		sess, err := m.Get(id)
		if err != nil {
			return err
		}
		now := time.Now()
		if paused {
			sess.Paused = true
			sess.PauseReason = strings.TrimSpace(reason)
			sess.PausedAt = now
		} else {
			sess.Paused = false
			sess.PauseReason = ""
			sess.PausedAt = time.Time{}
		}
		sess.UpdatedAt = now
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// MarkHandoffDelivered records handoffID in the session's DeliveredHandoffIDs list (idempotent)
// under an exclusive file lock to prevent duplicate hook injections.
func (m *Manager) MarkHandoffDelivered(sessionID, handoffID string) (*Session, error) {
	hid := strings.TrimSpace(handoffID)
	if hid == "" {
		return nil, errors.New("handoff ID is required")
	}

	var updated *Session
	err := m.withSessionLock(sessionID, func() error {
		sess, err := m.Get(sessionID)
		if err != nil {
			return err
		}
		for _, existing := range sess.DeliveredHandoffIDs {
			if existing == hid {
				updated = sess
				return nil
			}
		}
		sess.DeliveredHandoffIDs = append(sess.DeliveredHandoffIDs, hid)
		sess.UpdatedAt = time.Now()
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// SetActiveHandoff updates ActiveHandoffID for an existing session under an exclusive file lock.
// Passing an empty handoffID clears ActiveHandoffID.
func (m *Manager) SetActiveHandoff(sessionID, handoffID string) (*Session, error) {
	hid := strings.TrimSpace(handoffID)

	var updated *Session
	err := m.withSessionLock(sessionID, func() error {
		sess, err := m.Get(sessionID)
		if err != nil {
			return err
		}
		sess.ActiveHandoffID = hid
		sess.UpdatedAt = time.Now()
		if err := m.Save(sess); err != nil {
			return err
		}
		updated = sess
		return nil
	})
	return updated, err
}

// FindActiveByMode returns the most recently updated live session matching mode and workspace.
// If workspace is non-empty, only sessions matching that cleaned workspace path are considered.
// Returns ErrNoActiveSession if no matching live session exists.
func (m *Manager) FindActiveByMode(mode string, workspace string) (*Session, error) {
	normMode := core.NormalizeMode(mode)
	if normMode == "" {
		return nil, errors.New("mode is required")
	}

	normWorkspace := NormalizeWorkspace(workspace)

	sessions, err := m.List()
	if err != nil {
		return nil, err
	}

	for _, sess := range sessions {
		if !strings.EqualFold(sess.Mode, normMode) {
			continue
		}
		if normWorkspace != "" && !SameWorkspace(sess.Workspace, normWorkspace) {
			continue
		}
		if sess.PID > 0 && m.isAlive != nil && !m.isAlive(sess.PID) {
			continue
		}
		return sess, nil
	}

	return nil, fmt.Errorf("%w: mode=%s workspace=%s", ErrNoActiveSession, normMode, normWorkspace)
}

func normalizeMode(mode string) string {
	m := core.NormalizeMode(mode)
	if m == "" {
		return core.ModeDev
	}
	return m
}

func sanitizeID(id string) string {
	orig := strings.TrimSpace(id)
	replacer := strings.NewReplacer("/", "_", "\\", "_", "..", "_")
	s := replacer.Replace(orig)
	for strings.HasPrefix(s, ".") {
		s = "_" + strings.TrimPrefix(s, ".")
	}
	if s != orig {
		sum := sha256.Sum256([]byte(orig))
		s = s + "_" + hex.EncodeToString(sum[:4])
	}
	return s
}
