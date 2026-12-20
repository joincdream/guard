package handoff

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type sqliteStore struct {
	db *sql.DB
}

var (
	_ Store              = (*sqliteStore)(nil)
	_ WorkflowStore      = (*sqliteStore)(nil)
	_ ModeSemanticsStore = (*sqliteStore)(nil)
)

const sqliteSchema = `
CREATE TABLE IF NOT EXISTS handoff_tickets (
    id              TEXT PRIMARY KEY,
    root_id         TEXT NOT NULL,
    parent_id       TEXT,
    waiting_for_id  TEXT,
    type            TEXT NOT NULL,
    status          TEXT NOT NULL,
    from_mode       TEXT,
    from_session_id TEXT,
    to_mode         TEXT,
    to_session_id   TEXT,
    summary         TEXT NOT NULL,
    details_json    TEXT,
    references_json TEXT,
    targets_json    TEXT,
    payload         TEXT,
    resolution_json TEXT,
    approve_comment TEXT,
    reject_reason   TEXT,
    board_path      TEXT NOT NULL,
    created_at      DATETIME NOT NULL,
    updated_at      DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_tickets_status    ON handoff_tickets(status);
CREATE INDEX IF NOT EXISTS idx_tickets_root_id   ON handoff_tickets(root_id);
CREATE INDEX IF NOT EXISTS idx_tickets_to_target ON handoff_tickets(to_mode, to_session_id, status);

CREATE TABLE IF NOT EXISTS handoff_transitions (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ticket_id   TEXT NOT NULL REFERENCES handoff_tickets(id),
    from_status TEXT,
    to_status   TEXT NOT NULL,
    actor       TEXT NOT NULL,
    note        TEXT,
    created_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS handoff_threads (
    root_id    TEXT PRIMARY KEY,
    subject    TEXT NOT NULL DEFAULT '',
    status     TEXT NOT NULL DEFAULT 'open',
    closed_by  TEXT,
    closed_at  DATETIME,
    updated_at DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_threads_status ON handoff_threads(status);

CREATE TABLE IF NOT EXISTS workflow_config (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    preset_id   TEXT NOT NULL DEFAULT 'custom',
    version     INTEGER NOT NULL DEFAULT 1,
    policy_json TEXT NOT NULL,
    updated_by  TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    updated_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS workflow_revisions (
    version     INTEGER PRIMARY KEY,
    preset_id   TEXT NOT NULL,
    policy_json TEXT NOT NULL,
    actor       TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    created_at  DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS workflow_audit_logs (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    thread_id      TEXT NOT NULL DEFAULT '',
    from_mode      TEXT NOT NULL DEFAULT '',
    to_mode        TEXT NOT NULL DEFAULT '',
    handoff_type   TEXT NOT NULL DEFAULT '',
    escalate       INTEGER NOT NULL DEFAULT 0,
    decision       TEXT NOT NULL,
    violation_code TEXT NOT NULL DEFAULT '',
    reason         TEXT NOT NULL DEFAULT '',
    policy_version INTEGER NOT NULL DEFAULT 0,
    policy_source  TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_wf_audit_created  ON workflow_audit_logs(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_wf_audit_decision ON workflow_audit_logs(decision, created_at DESC);

CREATE TABLE IF NOT EXISTS mode_semantics_config (
    id             INTEGER PRIMARY KEY CHECK (id = 1),
    preset_id      TEXT NOT NULL DEFAULT 'custom',
    version        INTEGER NOT NULL DEFAULT 1,
    semantics_json TEXT NOT NULL,
    updated_by     TEXT NOT NULL,
    note           TEXT NOT NULL DEFAULT '',
    updated_at     DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS mode_semantics_revisions (
    version        INTEGER PRIMARY KEY,
    preset_id      TEXT NOT NULL,
    semantics_json TEXT NOT NULL,
    actor          TEXT NOT NULL,
    note           TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL
);
`

// NewSQLiteStore opens (or initializes) a SQLite WAL-mode Store at dbPath.
func NewSQLiteStore(dbPath string) (Store, error) {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: dbPath is required", ErrInvalidItem)
	}
	if trimmed != ":memory:" && !strings.HasPrefix(trimmed, "file:") {
		if err := os.MkdirAll(filepath.Dir(trimmed), 0o755); err != nil {
			return nil, fmt.Errorf("create state db dir: %w", err)
		}
	}

	db, err := sql.Open("sqlite", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open sqlite store: %w", err)
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("configure sqlite (%s): %w", p, err)
		}
	}

	if _, err := db.Exec(sqliteSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize sqlite schema: %w", err)
	}
	if err := ensureApproveCommentColumn(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &sqliteStore{db: db}, nil
}

func ensureApproveCommentColumn(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(handoff_tickets);`)
	if err != nil {
		return fmt.Errorf("inspect handoff_tickets columns: %w", err)
	}
	defer func() { _ = rows.Close() }()

	hasColumn := false
	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			return fmt.Errorf("scan handoff_tickets column info: %w", err)
		}
		if strings.EqualFold(name, "approve_comment") {
			hasColumn = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate handoff_tickets column info: %w", err)
	}
	if hasColumn {
		return nil
	}
	if _, err := db.Exec(`ALTER TABLE handoff_tickets ADD COLUMN approve_comment TEXT;`); err != nil {
		return fmt.Errorf("migrate handoff_tickets add approve_comment: %w", err)
	}
	return nil
}

func (s *sqliteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *sqliteStore) Create(ctx context.Context, item HandoffItem, initTransition StatusTransition) (HandoffItem, error) {
	now := time.Now().UTC()
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = item.CreatedAt
	}
	if item.RootID == "" {
		item.RootID = item.ID
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HandoffItem{}, fmt.Errorf("begin create tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := insertTicketTx(ctx, tx, item); err != nil {
		return HandoffItem{}, err
	}

	tr := normalizeTransition(initTransition, "", item.Status, item.CreatedAt)
	if err := insertTransitionTx(ctx, tx, item.ID, tr); err != nil {
		return HandoffItem{}, err
	}

	if err := upsertThreadOnCreateTx(ctx, tx, item.RootID, item.Summary, item.UpdatedAt); err != nil {
		return HandoffItem{}, err
	}

	if err := tx.Commit(); err != nil {
		return HandoffItem{}, fmt.Errorf("commit create tx: %w", err)
	}

	item.History = []StatusTransition{tr}
	return item, nil
}

func (s *sqliteStore) Get(ctx context.Context, id string) (*HandoffItem, error) {
	if !ValidSafeID(id) {
		return nil, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}
	item, err := getTicketQuerier(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	hist, err := loadTransitionsQuerier(ctx, s.db, id)
	if err != nil {
		return nil, err
	}
	item.History = hist
	return item, nil
}

func (s *sqliteStore) List(ctx context.Context, filter ListFilter) ([]HandoffItem, error) {
	var conds []string
	var args []any

	if filter.OnlyActive {
		conds = append(conds, "status IN (?, ?, ?, ?, ?, ?, ?, ?)")
		args = append(args,
			string(StatusPendingApproval),
			string(StatusSent),
			string(StatusQueued),
			string(StatusDelivered),
			string(StatusInProgress),
			string(StatusWaitingResponse),
			string(StatusPending),
			string(StatusApproved),
		)
	}
	if filter.Status != "" {
		switch filter.Status {
		case StatusPendingApproval:
			conds = append(conds, "status IN (?, ?)")
			args = append(args, string(StatusPendingApproval), string(StatusPending))
		case StatusSent:
			conds = append(conds, "status IN (?, ?, ?, ?, ?, ?, ?, ?, ?)")
			args = append(args,
				string(StatusSent),
				string(StatusApproved),
				string(StatusQueued),
				string(StatusDelivered),
				string(StatusInProgress),
				string(StatusWaitingResponse),
				string(StatusResolved),
				string(StatusAcked),
				string(StatusCancelled),
			)
		default:
			conds = append(conds, "status = ?")
			args = append(args, string(filter.Status))
		}
	}
	if strings.TrimSpace(filter.RootID) != "" {
		conds = append(conds, "root_id = ?")
		args = append(args, strings.TrimSpace(filter.RootID))
	}
	if strings.TrimSpace(filter.ParentID) != "" {
		conds = append(conds, "parent_id = ?")
		args = append(args, strings.TrimSpace(filter.ParentID))
	}
	if strings.TrimSpace(filter.ToMode) != "" {
		conds = append(conds, "LOWER(to_mode) = LOWER(?)")
		args = append(args, strings.TrimSpace(filter.ToMode))
	}
	if strings.TrimSpace(filter.ToSessionID) != "" {
		conds = append(conds, "to_session_id = ?")
		args = append(args, strings.TrimSpace(filter.ToSessionID))
	}

	query := ticketSelectColumns + " FROM handoff_tickets"
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += " ORDER BY created_at ASC, id ASC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list handoff tickets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]HandoffItem, 0)
	for rows.Next() {
		it, scanErr := scanTicket(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate handoff tickets: %w", err)
	}

	for i := range items {
		hist, histErr := loadTransitionsQuerier(ctx, s.db, items[i].ID)
		if histErr != nil {
			return nil, histErr
		}
		items[i].History = hist
	}
	return items, nil
}

func (s *sqliteStore) ListThread(ctx context.Context, rootID string) ([]HandoffItem, error) {
	if !ValidSafeID(rootID) {
		return nil, fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	return s.List(ctx, ListFilter{RootID: rootID})
}

func (s *sqliteStore) Transition(ctx context.Context, id string, to HandoffStatus, tr StatusTransition, mutate func(*HandoffItem) error) (*HandoffItem, error) {
	if !ValidSafeID(id) {
		return nil, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin transition tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	item, err := getTicketQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := ValidateStatusTransition(item.Status, to); err != nil {
		return nil, err
	}

	from := item.Status
	now := time.Now().UTC()
	item.Status = to
	item.UpdatedAt = now
	if mutate != nil {
		if err := mutate(item); err != nil {
			return nil, err
		}
	}

	if err := updateTicketTx(ctx, tx, *item); err != nil {
		return nil, err
	}

	normTr := normalizeTransition(tr, from, to, now)
	if err := insertTransitionTx(ctx, tx, item.ID, normTr); err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE handoff_threads SET updated_at = ? WHERE root_id = ?`, now, item.RootID); err != nil {
		return nil, fmt.Errorf("touch thread updated_at for %s: %w", item.RootID, err)
	}

	hist, err := loadTransitionsQuerier(ctx, tx, item.ID)
	if err != nil {
		return nil, err
	}
	item.History = hist

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit transition tx: %w", err)
	}
	return item, nil
}

func (s *sqliteStore) GetThreadState(ctx context.Context, rootID string) (*ThreadState, error) {
	trimmed := strings.TrimSpace(rootID)
	if !ValidSafeID(trimmed) {
		return nil, fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}

	st, found, err := queryThreadRow(ctx, s.db, trimmed)
	if err != nil {
		return nil, err
	}
	if found {
		return &st, nil
	}

	fallback, ok, err := deriveLegacyThreadState(ctx, s.db, trimmed)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: thread %s", ErrNotFound, trimmed)
	}
	return &fallback, nil
}

func (s *sqliteStore) ListThreadStates(ctx context.Context) (map[string]ThreadState, error) {
	res := make(map[string]ThreadState)

	rows, err := s.db.QueryContext(ctx, `
SELECT root_id, subject, status, closed_by, closed_at, updated_at
FROM handoff_threads`)
	if err != nil {
		return nil, fmt.Errorf("list handoff threads: %w", err)
	}
	for rows.Next() {
		st, scanErr := scanThreadState(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		res[st.RootID] = st
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate handoff threads: %w", err)
	}
	_ = rows.Close()

	// Fallback for legacy DB rows that have tickets without a handoff_threads entry.
	tRows, err := s.db.QueryContext(ctx, `
SELECT root_id, status, summary, updated_at
FROM handoff_tickets
ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list ticket roots for thread states: %w", err)
	}
	defer func() { _ = tRows.Close() }()

	type legacyAgg struct {
		subject     string
		allTerminal bool
		updatedAt   time.Time
	}
	missing := make(map[string]*legacyAgg)
	for tRows.Next() {
		var (
			rootID    string
			rawStatus string
			summary   string
			updatedAt time.Time
		)
		if err := tRows.Scan(&rootID, &rawStatus, &summary, &updatedAt); err != nil {
			return nil, fmt.Errorf("scan ticket root state: %w", err)
		}
		if _, exists := res[rootID]; exists {
			continue
		}
		agg, ok := missing[rootID]
		if !ok {
			agg = &legacyAgg{
				subject:     summary,
				allTerminal: true,
				updatedAt:   updatedAt.UTC(),
			}
			missing[rootID] = agg
		}
		if !isLegacyTerminalStatus(HandoffStatus(rawStatus)) {
			agg.allTerminal = false
		}
		if updatedAt.UTC().After(agg.updatedAt) {
			agg.updatedAt = updatedAt.UTC()
		}
	}
	if err := tRows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ticket roots for thread states: %w", err)
	}

	for rootID, agg := range missing {
		status := ThreadOpen
		if agg.allTerminal {
			status = ThreadClosed
		}
		res[rootID] = ThreadState{
			RootID:    rootID,
			Subject:   agg.subject,
			Status:    status,
			UpdatedAt: agg.updatedAt,
		}
	}
	return res, nil
}

func (s *sqliteStore) SetThreadStatus(ctx context.Context, rootID string, status ThreadStatus, actor string, at time.Time) (ThreadState, error) {
	trimmed := strings.TrimSpace(rootID)
	if !ValidSafeID(trimmed) {
		return ThreadState{}, fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}
	if !ValidThreadStatus(status) {
		return ThreadState{}, fmt.Errorf("%w: invalid thread status %q", ErrInvalidItem, status)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	} else {
		at = at.UTC()
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ThreadState{}, fmt.Errorf("begin set thread status tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	existing, found, err := queryThreadRow(ctx, tx, trimmed)
	if err != nil {
		return ThreadState{}, err
	}
	subject := existing.Subject
	if !found {
		fallback, ok, fbErr := deriveLegacyThreadState(ctx, tx, trimmed)
		if fbErr != nil {
			return ThreadState{}, fbErr
		}
		if !ok {
			return ThreadState{}, fmt.Errorf("%w: thread %s", ErrNotFound, trimmed)
		}
		subject = fallback.Subject
	}

	var closedBy sql.NullString
	var closedAt sql.NullTime
	result := ThreadState{
		RootID:    trimmed,
		Subject:   subject,
		Status:    status,
		UpdatedAt: at,
	}
	if status == ThreadClosed {
		closedBy = sql.NullString{String: cleanActor, Valid: true}
		closedAt = sql.NullTime{Time: at, Valid: true}
		atCopy := at
		result.ClosedBy = cleanActor
		result.ClosedAt = &atCopy
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO handoff_threads (root_id, subject, status, closed_by, closed_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(root_id) DO UPDATE SET
	status = excluded.status,
	closed_by = excluded.closed_by,
	closed_at = excluded.closed_at,
	updated_at = excluded.updated_at`,
		trimmed, subject, string(status), closedBy, closedAt, at,
	)
	if err != nil {
		return ThreadState{}, fmt.Errorf("upsert thread status %s: %w", trimmed, err)
	}

	if err := tx.Commit(); err != nil {
		return ThreadState{}, fmt.Errorf("commit set thread status tx: %w", err)
	}
	return result, nil
}

func (s *sqliteStore) DeleteThread(ctx context.Context, rootID string) error {
	trimmed := strings.TrimSpace(rootID)
	if !ValidSafeID(trimmed) {
		return fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, rootID)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete thread tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `
SELECT (SELECT COUNT(*) FROM handoff_tickets WHERE root_id = ?) +
       (SELECT COUNT(*) FROM handoff_threads WHERE root_id = ?)`, trimmed, trimmed).Scan(&count); err != nil {
		return fmt.Errorf("check thread existence %s: %w", trimmed, err)
	}
	if count == 0 {
		return fmt.Errorf("%w: thread %s", ErrNotFound, trimmed)
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM handoff_transitions
WHERE ticket_id IN (SELECT id FROM handoff_tickets WHERE root_id = ?)`, trimmed); err != nil {
		return fmt.Errorf("delete thread transitions %s: %w", trimmed, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM handoff_tickets WHERE root_id = ?`, trimmed); err != nil {
		return fmt.Errorf("delete thread tickets %s: %w", trimmed, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM handoff_threads WHERE root_id = ?`, trimmed); err != nil {
		return fmt.Errorf("delete thread row %s: %w", trimmed, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete thread tx: %w", err)
	}
	return nil
}

func (s *sqliteStore) DeleteMessage(ctx context.Context, id string) (string, error) {
	trimmed := strings.TrimSpace(id)
	if !ValidSafeID(trimmed) {
		return "", fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin delete message tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var rootID string
	if err := tx.QueryRowContext(ctx, `SELECT root_id FROM handoff_tickets WHERE id = ?`, trimmed).Scan(&rootID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("%w: %s", ErrNotFound, trimmed)
		}
		return "", fmt.Errorf("lookup message root_id %s: %w", trimmed, err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM handoff_transitions WHERE ticket_id = ?`, trimmed); err != nil {
		return "", fmt.Errorf("delete message transitions %s: %w", trimmed, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM handoff_tickets WHERE id = ?`, trimmed); err != nil {
		return "", fmt.Errorf("delete message ticket %s: %w", trimmed, err)
	}

	var remaining int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM handoff_tickets WHERE root_id = ?`, rootID).Scan(&remaining); err != nil {
		return "", fmt.Errorf("count remaining tickets for %s: %w", rootID, err)
	}
	if remaining == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM handoff_threads WHERE root_id = ?`, rootID); err != nil {
			return "", fmt.Errorf("delete empty thread %s: %w", rootID, err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE handoff_threads SET updated_at = ? WHERE root_id = ?`, time.Now().UTC(), rootID); err != nil {
			return "", fmt.Errorf("touch thread %s after message delete: %w", rootID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit delete message tx: %w", err)
	}
	return rootID, nil
}

func upsertThreadOnCreateTx(ctx context.Context, tx *sql.Tx, rootID, subject string, updatedAt time.Time) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO handoff_threads (root_id, subject, status, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(root_id) DO UPDATE SET updated_at = excluded.updated_at`,
		rootID, subject, string(ThreadOpen), updatedAt.UTC(),
	)
	if err != nil {
		return fmt.Errorf("upsert handoff thread %s: %w", rootID, err)
	}
	return nil
}

func queryThreadRow(ctx context.Context, q sqlQuerier, rootID string) (ThreadState, bool, error) {
	row := q.QueryRowContext(ctx, `
SELECT root_id, subject, status, closed_by, closed_at, updated_at
FROM handoff_threads
WHERE root_id = ?`, rootID)
	st, err := scanThreadState(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ThreadState{}, false, nil
		}
		return ThreadState{}, false, fmt.Errorf("get handoff thread %s: %w", rootID, err)
	}
	return st, true, nil
}

func scanThreadState(sc rowScanner) (ThreadState, error) {
	var (
		st        ThreadState
		statusStr string
		closedBy  sql.NullString
		closedAt  sql.NullTime
		updatedAt time.Time
	)
	if err := sc.Scan(&st.RootID, &st.Subject, &statusStr, &closedBy, &closedAt, &updatedAt); err != nil {
		return ThreadState{}, err
	}
	st.Status = ThreadStatus(statusStr)
	if !ValidThreadStatus(st.Status) {
		st.Status = ThreadOpen
	}
	st.ClosedBy = closedBy.String
	if closedAt.Valid {
		t := closedAt.Time.UTC()
		st.ClosedAt = &t
	}
	st.UpdatedAt = updatedAt.UTC()
	return st, nil
}

func deriveLegacyThreadState(ctx context.Context, q sqlQuerier, rootID string) (ThreadState, bool, error) {
	rows, err := q.QueryContext(ctx, `
SELECT status, summary, updated_at
FROM handoff_tickets
WHERE root_id = ?
ORDER BY created_at ASC, id ASC`, rootID)
	if err != nil {
		return ThreadState{}, false, fmt.Errorf("derive legacy thread state %s: %w", rootID, err)
	}
	defer func() { _ = rows.Close() }()

	var (
		found       bool
		subject     string
		allTerminal = true
		maxUpdated  time.Time
	)
	for rows.Next() {
		var (
			rawStatus string
			summary   string
			updatedAt time.Time
		)
		if err := rows.Scan(&rawStatus, &summary, &updatedAt); err != nil {
			return ThreadState{}, false, fmt.Errorf("scan legacy ticket for %s: %w", rootID, err)
		}
		if !found {
			found = true
			subject = summary
			maxUpdated = updatedAt.UTC()
		}
		if !isLegacyTerminalStatus(HandoffStatus(rawStatus)) {
			allTerminal = false
		}
		if updatedAt.UTC().After(maxUpdated) {
			maxUpdated = updatedAt.UTC()
		}
	}
	if err := rows.Err(); err != nil {
		return ThreadState{}, false, err
	}
	if !found {
		return ThreadState{}, false, nil
	}
	status := ThreadOpen
	if allTerminal {
		status = ThreadClosed
	}
	return ThreadState{
		RootID:    rootID,
		Subject:   subject,
		Status:    status,
		UpdatedAt: maxUpdated,
	}, true, nil
}

// --- SQLite internal helpers ---

const ticketSelectColumns = `SELECT
	id, root_id, parent_id, waiting_for_id, type, status,
	from_mode, from_session_id, to_mode, to_session_id,
	summary, details_json, references_json, targets_json, payload,
	resolution_json, approve_comment, reject_reason, board_path, created_at, updated_at`

type sqlQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTicket(sc rowScanner) (HandoffItem, error) {
	var (
		it             HandoffItem
		parentID       sql.NullString
		waitingForID   sql.NullString
		fromMode       sql.NullString
		fromSessionID  sql.NullString
		toMode         sql.NullString
		toSessionID    sql.NullString
		detailsJSON    sql.NullString
		referencesJSON sql.NullString
		targetsJSON    sql.NullString
		payload        sql.NullString
		resolutionJSON sql.NullString
		approveComment sql.NullString
		rejectReason   sql.NullString
		typeStr        string
		statusStr      string
		createdAt      time.Time
		updatedAt      time.Time
	)

	err := sc.Scan(
		&it.ID, &it.RootID, &parentID, &waitingForID, &typeStr, &statusStr,
		&fromMode, &fromSessionID, &toMode, &toSessionID,
		&it.Summary, &detailsJSON, &referencesJSON, &targetsJSON, &payload,
		&resolutionJSON, &approveComment, &rejectReason, &it.BoardPath, &createdAt, &updatedAt,
	)
	if err != nil {
		return HandoffItem{}, err
	}

	it.ParentID = parentID.String
	it.WaitingForID = waitingForID.String
	it.Type = HandoffType(typeStr)
	it.From = HandoffNode{Mode: fromMode.String, SessionID: fromSessionID.String}
	it.To = HandoffNode{Mode: toMode.String, SessionID: toSessionID.String}
	it.Status = NormalizeLegacyStatus(HandoffStatus(statusStr), it.To.SessionID != "")
	it.Payload = payload.String
	it.ApproveComment = approveComment.String
	it.RejectReason = rejectReason.String
	it.CreatedAt = createdAt.UTC()
	it.UpdatedAt = updatedAt.UTC()

	if detailsJSON.Valid && strings.TrimSpace(detailsJSON.String) != "" {
		var d HandoffDetails
		if err := json.Unmarshal([]byte(detailsJSON.String), &d); err != nil {
			return HandoffItem{}, fmt.Errorf("unmarshal details for %s: %w", it.ID, err)
		}
		it.Details = &d
	}
	if referencesJSON.Valid && strings.TrimSpace(referencesJSON.String) != "" {
		if err := json.Unmarshal([]byte(referencesJSON.String), &it.References); err != nil {
			return HandoffItem{}, fmt.Errorf("unmarshal references for %s: %w", it.ID, err)
		}
	}
	if targetsJSON.Valid && strings.TrimSpace(targetsJSON.String) != "" {
		if err := json.Unmarshal([]byte(targetsJSON.String), &it.Targets); err != nil {
			return HandoffItem{}, fmt.Errorf("unmarshal targets for %s: %w", it.ID, err)
		}
	}
	if resolutionJSON.Valid && strings.TrimSpace(resolutionJSON.String) != "" {
		var r HandoffResolution
		if err := json.Unmarshal([]byte(resolutionJSON.String), &r); err != nil {
			return HandoffItem{}, fmt.Errorf("unmarshal resolution for %s: %w", it.ID, err)
		}
		it.Resolution = &r
	}
	return it, nil
}

func getTicketQuerier(ctx context.Context, q sqlQuerier, id string) (*HandoffItem, error) {
	row := q.QueryRowContext(ctx, ticketSelectColumns+" FROM handoff_tickets WHERE id = ?", id)
	it, err := scanTicket(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, fmt.Errorf("get handoff ticket %s: %w", id, err)
	}
	return &it, nil
}

func insertTicketTx(ctx context.Context, tx *sql.Tx, item HandoffItem) error {
	detailsJSON, err := marshalOptionalJSON(item.Details)
	if err != nil {
		return err
	}
	refsJSON, err := marshalOptionalSlice(item.References)
	if err != nil {
		return err
	}
	targetsJSON, err := marshalOptionalSlice(item.Targets)
	if err != nil {
		return err
	}
	resJSON, err := marshalOptionalJSON(item.Resolution)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO handoff_tickets (
	id, root_id, parent_id, waiting_for_id, type, status,
	from_mode, from_session_id, to_mode, to_session_id,
	summary, details_json, references_json, targets_json, payload,
	resolution_json, approve_comment, reject_reason, board_path, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.RootID, nullString(item.ParentID), nullString(item.WaitingForID),
		string(item.Type), string(item.Status),
		nullString(item.From.Mode), nullString(item.From.SessionID),
		nullString(item.To.Mode), nullString(item.To.SessionID),
		item.Summary, detailsJSON, refsJSON, targetsJSON, nullString(item.Payload),
		resJSON, nullString(item.ApproveComment), nullString(item.RejectReason), item.BoardPath,
		item.CreatedAt.UTC(), item.UpdatedAt.UTC(),
	)
	if err != nil {
		return fmt.Errorf("insert handoff ticket %s: %w", item.ID, err)
	}
	return nil
}

func updateTicketTx(ctx context.Context, tx *sql.Tx, item HandoffItem) error {
	detailsJSON, err := marshalOptionalJSON(item.Details)
	if err != nil {
		return err
	}
	refsJSON, err := marshalOptionalSlice(item.References)
	if err != nil {
		return err
	}
	targetsJSON, err := marshalOptionalSlice(item.Targets)
	if err != nil {
		return err
	}
	resJSON, err := marshalOptionalJSON(item.Resolution)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `
UPDATE handoff_tickets SET
	root_id = ?, parent_id = ?, waiting_for_id = ?, type = ?, status = ?,
	from_mode = ?, from_session_id = ?, to_mode = ?, to_session_id = ?,
	summary = ?, details_json = ?, references_json = ?, targets_json = ?, payload = ?,
	resolution_json = ?, approve_comment = ?, reject_reason = ?, board_path = ?, updated_at = ?
WHERE id = ?`,
		item.RootID, nullString(item.ParentID), nullString(item.WaitingForID),
		string(item.Type), string(item.Status),
		nullString(item.From.Mode), nullString(item.From.SessionID),
		nullString(item.To.Mode), nullString(item.To.SessionID),
		item.Summary, detailsJSON, refsJSON, targetsJSON, nullString(item.Payload),
		resJSON, nullString(item.ApproveComment), nullString(item.RejectReason), item.BoardPath,
		item.UpdatedAt.UTC(), item.ID,
	)
	if err != nil {
		return fmt.Errorf("update handoff ticket %s: %w", item.ID, err)
	}
	return nil
}

func insertTransitionTx(ctx context.Context, tx *sql.Tx, ticketID string, tr StatusTransition) error {
	_, err := tx.ExecContext(ctx, `
INSERT INTO handoff_transitions (ticket_id, from_status, to_status, actor, note, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		ticketID, nullString(string(tr.From)), string(tr.To), tr.Actor, nullString(tr.Note), tr.Timestamp.UTC(),
	)
	if err != nil {
		return fmt.Errorf("insert handoff transition for %s: %w", ticketID, err)
	}
	return nil
}

func loadTransitionsQuerier(ctx context.Context, q sqlQuerier, ticketID string) ([]StatusTransition, error) {
	rows, err := q.QueryContext(ctx, `
SELECT from_status, to_status, actor, note, created_at
FROM handoff_transitions
WHERE ticket_id = ?
ORDER BY id ASC`, ticketID)
	if err != nil {
		return nil, fmt.Errorf("load transitions for %s: %w", ticketID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []StatusTransition
	for rows.Next() {
		var (
			fromStatus sql.NullString
			toStatus   string
			actor      string
			note       sql.NullString
			ts         time.Time
		)
		if err := rows.Scan(&fromStatus, &toStatus, &actor, &note, &ts); err != nil {
			return nil, fmt.Errorf("scan transition for %s: %w", ticketID, err)
		}
		out = append(out, StatusTransition{
			From:      HandoffStatus(fromStatus.String),
			To:        HandoffStatus(toStatus),
			Actor:     actor,
			Note:      note.String,
			Timestamp: ts.UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func normalizeTransition(tr StatusTransition, defaultFrom, defaultTo HandoffStatus, defaultTime time.Time) StatusTransition {
	if tr.From == "" {
		tr.From = defaultFrom
	}
	if tr.To == "" {
		tr.To = defaultTo
	}
	if strings.TrimSpace(tr.Actor) == "" {
		tr.Actor = "system"
	}
	if tr.Timestamp.IsZero() {
		tr.Timestamp = defaultTime.UTC()
	} else {
		tr.Timestamp = tr.Timestamp.UTC()
	}
	return tr
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func marshalOptionalJSON(v any) (sql.NullString, error) {
	if v == nil {
		return sql.NullString{}, nil
	}
	switch typed := v.(type) {
	case *HandoffDetails:
		if typed == nil {
			return sql.NullString{}, nil
		}
	case *HandoffResolution:
		if typed == nil {
			return sql.NullString{}, nil
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

func marshalOptionalSlice(s []string) (sql.NullString, error) {
	if len(s) == 0 {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

// --- WorkflowStore implementation ---

func (s *sqliteStore) GetWorkflowConfig(ctx context.Context) (*WorkflowConfigRecord, error) {
	var (
		rec        WorkflowConfigRecord
		policyJSON string
		updatedAt  time.Time
	)
	err := s.db.QueryRowContext(ctx, `
SELECT preset_id, version, policy_json, updated_by, note, updated_at
FROM workflow_config
WHERE id = 1`).Scan(&rec.PresetID, &rec.Version, &policyJSON, &rec.UpdatedBy, &rec.Note, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get workflow config: %w", err)
	}
	if err := json.Unmarshal([]byte(policyJSON), &rec.Policy); err != nil {
		return nil, fmt.Errorf("unmarshal workflow config policy: %w", err)
	}
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func (s *sqliteStore) SaveWorkflowConfig(ctx context.Context, presetID string, wf WorkflowPolicy, actor, note string) (WorkflowConfigRecord, error) {
	if err := ValidateWorkflowPolicy(wf); err != nil {
		return WorkflowConfigRecord{}, err
	}
	norm := normalizeWorkflowPolicy(wf)
	policyBytes, err := json.Marshal(norm)
	if err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("marshal workflow policy: %w", err)
	}

	pid := strings.ToLower(strings.TrimSpace(presetID))
	if pid == "" {
		pid = WorkflowPresetCustom
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	cleanNote := strings.TrimSpace(note)
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("begin save workflow config tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := saveWorkflowConfigTx(ctx, tx, pid, norm, string(policyBytes), cleanActor, cleanNote, now)
	if err != nil {
		return WorkflowConfigRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("commit save workflow config tx: %w", err)
	}
	return rec, nil
}

func (s *sqliteStore) ClearWorkflowConfig(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM workflow_config WHERE id = 1`); err != nil {
		return fmt.Errorf("clear workflow config: %w", err)
	}
	return nil
}

func (s *sqliteStore) ListWorkflowRevisions(ctx context.Context, limit int) ([]WorkflowRevision, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT version, preset_id, policy_json, actor, note, created_at
FROM workflow_revisions
ORDER BY version DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list workflow revisions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]WorkflowRevision, 0)
	for rows.Next() {
		var (
			rev        WorkflowRevision
			policyJSON string
			createdAt  time.Time
		)
		if err := rows.Scan(&rev.Version, &rev.PresetID, &policyJSON, &rev.Actor, &rev.Note, &createdAt); err != nil {
			return nil, fmt.Errorf("scan workflow revision: %w", err)
		}
		if err := json.Unmarshal([]byte(policyJSON), &rev.Policy); err != nil {
			return nil, fmt.Errorf("unmarshal workflow revision v%d: %w", rev.Version, err)
		}
		rev.CreatedAt = createdAt.UTC()
		out = append(out, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate workflow revisions: %w", err)
	}
	return out, nil
}

func (s *sqliteStore) RollbackWorkflowConfig(ctx context.Context, targetVersion int, actor, note string) (WorkflowConfigRecord, error) {
	if targetVersion <= 0 {
		return WorkflowConfigRecord{}, fmt.Errorf("%w: target version must be positive", ErrInvalidItem)
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = fmt.Sprintf("rollback to v%d", targetVersion)
	}
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("begin rollback workflow config tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		presetID   string
		policyJSON string
	)
	err = tx.QueryRowContext(ctx, `
SELECT preset_id, policy_json
FROM workflow_revisions
WHERE version = ?`, targetVersion).Scan(&presetID, &policyJSON)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WorkflowConfigRecord{}, fmt.Errorf("%w: workflow revision v%d", ErrNotFound, targetVersion)
		}
		return WorkflowConfigRecord{}, fmt.Errorf("lookup workflow revision v%d: %w", targetVersion, err)
	}

	var wf WorkflowPolicy
	if err := json.Unmarshal([]byte(policyJSON), &wf); err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("unmarshal workflow revision v%d: %w", targetVersion, err)
	}
	if err := ValidateWorkflowPolicy(wf); err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("invalid workflow revision v%d: %w", targetVersion, err)
	}
	norm := normalizeWorkflowPolicy(wf)
	normBytes, err := json.Marshal(norm)
	if err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("marshal rollback workflow policy: %w", err)
	}

	rec, err := saveWorkflowConfigTx(ctx, tx, presetID, norm, string(normBytes), cleanActor, cleanNote, now)
	if err != nil {
		return WorkflowConfigRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("commit rollback workflow config tx: %w", err)
	}
	return rec, nil
}

func saveWorkflowConfigTx(
	ctx context.Context,
	tx *sql.Tx,
	presetID string,
	norm WorkflowPolicy,
	policyJSON string,
	actor string,
	note string,
	now time.Time,
) (WorkflowConfigRecord, error) {
	var nextVersion int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM workflow_revisions`).Scan(&nextVersion); err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("allocate workflow revision version: %w", err)
	}

	_, err := tx.ExecContext(ctx, `
INSERT INTO workflow_config (id, preset_id, version, policy_json, updated_by, note, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	preset_id = excluded.preset_id,
	version = excluded.version,
	policy_json = excluded.policy_json,
	updated_by = excluded.updated_by,
	note = excluded.note,
	updated_at = excluded.updated_at`,
		presetID, nextVersion, policyJSON, actor, note, now,
	)
	if err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("upsert workflow_config: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO workflow_revisions (version, preset_id, policy_json, actor, note, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		nextVersion, presetID, policyJSON, actor, note, now,
	)
	if err != nil {
		return WorkflowConfigRecord{}, fmt.Errorf("insert workflow_revisions v%d: %w", nextVersion, err)
	}

	return WorkflowConfigRecord{
		PresetID:  presetID,
		Version:   nextVersion,
		Policy:    norm,
		UpdatedBy: actor,
		Note:      note,
		UpdatedAt: now,
	}, nil
}

func (s *sqliteStore) AppendWorkflowAudit(ctx context.Context, entry WorkflowAuditEntry) error {
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	} else {
		createdAt = createdAt.UTC()
	}
	escalateInt := 0
	if entry.Escalate {
		escalateInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO workflow_audit_logs (
	thread_id, from_mode, to_mode, handoff_type, escalate,
	decision, violation_code, reason, policy_version, policy_source, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		strings.TrimSpace(entry.ThreadID),
		strings.ToLower(strings.TrimSpace(entry.FromMode)),
		strings.ToLower(strings.TrimSpace(entry.ToMode)),
		strings.ToLower(strings.TrimSpace(entry.HandoffType)),
		escalateInt,
		strings.ToLower(strings.TrimSpace(entry.Decision)),
		strings.TrimSpace(entry.ViolationCode),
		strings.TrimSpace(entry.Reason),
		entry.PolicyVersion,
		strings.TrimSpace(entry.PolicySource),
		createdAt,
	)
	if err != nil {
		return fmt.Errorf("append workflow audit: %w", err)
	}
	return nil
}

func (s *sqliteStore) ListWorkflowAudits(ctx context.Context, decision string, limit int) ([]WorkflowAuditEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	normDecision := strings.ToLower(strings.TrimSpace(decision))
	if normDecision != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, thread_id, from_mode, to_mode, handoff_type, escalate,
       decision, violation_code, reason, policy_version, policy_source, created_at
FROM workflow_audit_logs
WHERE LOWER(decision) = ?
ORDER BY created_at DESC, id DESC
LIMIT ?`, normDecision, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, thread_id, from_mode, to_mode, handoff_type, escalate,
       decision, violation_code, reason, policy_version, policy_source, created_at
FROM workflow_audit_logs
ORDER BY created_at DESC, id DESC
LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list workflow audits: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]WorkflowAuditEntry, 0)
	for rows.Next() {
		var (
			e           WorkflowAuditEntry
			escalateInt int
			createdAt   time.Time
		)
		if err := rows.Scan(
			&e.ID, &e.ThreadID, &e.FromMode, &e.ToMode, &e.HandoffType, &escalateInt,
			&e.Decision, &e.ViolationCode, &e.Reason, &e.PolicyVersion, &e.PolicySource, &createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan workflow audit: %w", err)
		}
		e.Escalate = escalateInt != 0
		e.CreatedAt = createdAt.UTC()
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate workflow audits: %w", err)
	}
	return out, nil
}

func (s *sqliteStore) CountWorkflowAuditsSince(ctx context.Context, decision string, since time.Time) (int, error) {
	normDecision := strings.ToLower(strings.TrimSpace(decision))
	sinceUTC := since.UTC()
	var count int
	var err error
	if normDecision != "" {
		err = s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM workflow_audit_logs
WHERE LOWER(decision) = ? AND created_at >= ?`, normDecision, sinceUTC).Scan(&count)
	} else {
		err = s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM workflow_audit_logs
WHERE created_at >= ?`, sinceUTC).Scan(&count)
	}
	if err != nil {
		return 0, fmt.Errorf("count workflow audits: %w", err)
	}
	return count, nil
}

func (s *sqliteStore) LatestWorkflowAuditID(ctx context.Context) (int64, error) {
	var id int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM workflow_audit_logs`).Scan(&id); err != nil {
		return 0, fmt.Errorf("latest workflow audit id: %w", err)
	}
	return id, nil
}

// --- ModeSemanticsStore implementation ---

func (s *sqliteStore) GetModeSemanticsConfig(ctx context.Context) (*ModeSemanticsConfigRecord, error) {
	var (
		rec           ModeSemanticsConfigRecord
		semanticsJSON string
		updatedAt     time.Time
	)
	err := s.db.QueryRowContext(ctx, `
SELECT preset_id, version, semantics_json, updated_by, note, updated_at
FROM mode_semantics_config
WHERE id = 1`).Scan(&rec.PresetID, &rec.Version, &semanticsJSON, &rec.UpdatedBy, &rec.Note, &updatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("get mode semantics config: %w", err)
	}
	if err := json.Unmarshal([]byte(semanticsJSON), &rec.Policy); err != nil {
		return nil, fmt.Errorf("unmarshal mode semantics config: %w", err)
	}
	rec.UpdatedAt = updatedAt.UTC()
	return &rec, nil
}

func (s *sqliteStore) SaveModeSemanticsConfig(ctx context.Context, presetID string, pol ModeSemanticsPolicy, actor, note string) (ModeSemanticsConfigRecord, error) {
	if err := ValidateModeSemantics(pol); err != nil {
		return ModeSemanticsConfigRecord{}, err
	}
	norm := normalizeModeSemanticsPolicy(pol)
	semBytes, err := json.Marshal(norm)
	if err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("marshal mode semantics policy: %w", err)
	}

	pid := strings.ToLower(strings.TrimSpace(presetID))
	if pid == "" {
		pid = SemanticsPresetCustom
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	cleanNote := strings.TrimSpace(note)
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("begin save mode semantics tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rec, err := saveModeSemanticsConfigTx(ctx, tx, pid, norm, string(semBytes), cleanActor, cleanNote, now)
	if err != nil {
		return ModeSemanticsConfigRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("commit save mode semantics tx: %w", err)
	}
	return rec, nil
}

func (s *sqliteStore) ClearModeSemanticsConfig(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM mode_semantics_config WHERE id = 1`); err != nil {
		return fmt.Errorf("clear mode semantics config: %w", err)
	}
	return nil
}

func (s *sqliteStore) ListModeSemanticsRevisions(ctx context.Context, limit int) ([]ModeSemanticsRevision, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT version, preset_id, semantics_json, actor, note, created_at
FROM mode_semantics_revisions
ORDER BY version DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list mode semantics revisions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]ModeSemanticsRevision, 0)
	for rows.Next() {
		var (
			rev           ModeSemanticsRevision
			semanticsJSON string
			createdAt     time.Time
		)
		if err := rows.Scan(&rev.Version, &rev.PresetID, &semanticsJSON, &rev.Actor, &rev.Note, &createdAt); err != nil {
			return nil, fmt.Errorf("scan mode semantics revision: %w", err)
		}
		if err := json.Unmarshal([]byte(semanticsJSON), &rev.Policy); err != nil {
			return nil, fmt.Errorf("unmarshal mode semantics revision v%d: %w", rev.Version, err)
		}
		rev.CreatedAt = createdAt.UTC()
		out = append(out, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate mode semantics revisions: %w", err)
	}
	return out, nil
}

func (s *sqliteStore) RollbackModeSemanticsConfig(ctx context.Context, targetVersion int, actor, note string) (ModeSemanticsConfigRecord, error) {
	if targetVersion <= 0 {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: target version must be positive", ErrInvalidItem)
	}
	cleanActor := strings.TrimSpace(actor)
	if cleanActor == "" {
		cleanActor = "user"
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = fmt.Sprintf("rollback to v%d", targetVersion)
	}
	now := time.Now().UTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("begin rollback mode semantics tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		presetID      string
		semanticsJSON string
	)
	err = tx.QueryRowContext(ctx, `
SELECT preset_id, semantics_json
FROM mode_semantics_revisions
WHERE version = ?`, targetVersion).Scan(&presetID, &semanticsJSON)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ModeSemanticsConfigRecord{}, fmt.Errorf("%w: mode semantics revision v%d", ErrNotFound, targetVersion)
		}
		return ModeSemanticsConfigRecord{}, fmt.Errorf("lookup mode semantics revision v%d: %w", targetVersion, err)
	}

	var pol ModeSemanticsPolicy
	if err := json.Unmarshal([]byte(semanticsJSON), &pol); err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("unmarshal mode semantics revision v%d: %w", targetVersion, err)
	}
	if err := ValidateModeSemantics(pol); err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("invalid mode semantics revision v%d: %w", targetVersion, err)
	}
	norm := normalizeModeSemanticsPolicy(pol)
	normBytes, err := json.Marshal(norm)
	if err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("marshal rollback mode semantics policy: %w", err)
	}

	rec, err := saveModeSemanticsConfigTx(ctx, tx, presetID, norm, string(normBytes), cleanActor, cleanNote, now)
	if err != nil {
		return ModeSemanticsConfigRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("commit rollback mode semantics tx: %w", err)
	}
	return rec, nil
}

func saveModeSemanticsConfigTx(
	ctx context.Context,
	tx *sql.Tx,
	presetID string,
	norm ModeSemanticsPolicy,
	semanticsJSON string,
	actor string,
	note string,
	now time.Time,
) (ModeSemanticsConfigRecord, error) {
	var nextVersion int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM mode_semantics_revisions`).Scan(&nextVersion); err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("allocate mode semantics revision version: %w", err)
	}

	_, err := tx.ExecContext(ctx, `
INSERT INTO mode_semantics_config (id, preset_id, version, semantics_json, updated_by, note, updated_at)
VALUES (1, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	preset_id = excluded.preset_id,
	version = excluded.version,
	semantics_json = excluded.semantics_json,
	updated_by = excluded.updated_by,
	note = excluded.note,
	updated_at = excluded.updated_at`,
		presetID, nextVersion, semanticsJSON, actor, note, now,
	)
	if err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("upsert mode_semantics_config: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO mode_semantics_revisions (version, preset_id, semantics_json, actor, note, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		nextVersion, presetID, semanticsJSON, actor, note, now,
	)
	if err != nil {
		return ModeSemanticsConfigRecord{}, fmt.Errorf("insert mode_semantics_revisions v%d: %w", nextVersion, err)
	}

	return ModeSemanticsConfigRecord{
		PresetID:  presetID,
		Version:   nextVersion,
		Policy:    norm,
		UpdatedBy: actor,
		Note:      note,
		UpdatedAt: now,
	}, nil
}
