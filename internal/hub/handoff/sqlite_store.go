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

var _ Store = (*sqliteStore)(nil)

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

	return &sqliteStore{db: db}, nil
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
		conds = append(conds, "status IN (?, ?, ?, ?, ?, ?, ?)")
		args = append(args,
			string(StatusPendingApproval),
			string(StatusQueued),
			string(StatusDelivered),
			string(StatusInProgress),
			string(StatusWaitingResponse),
			string(StatusPending),
			string(StatusApproved),
		)
	}
	if filter.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, string(filter.Status))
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

func (s *sqliteStore) CreateChildAndWaitParent(ctx context.Context, parentID string, child HandoffItem, parentTr, childTr StatusTransition) (AskResult, error) {
	if !ValidSafeID(parentID) {
		return AskResult{}, fmt.Errorf("%w: invalid parent_id %q", ErrInvalidItem, parentID)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AskResult{}, fmt.Errorf("begin ask tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	parent, err := getTicketQuerier(ctx, tx, parentID)
	if err != nil {
		return AskResult{}, err
	}
	if parent.Status != StatusInProgress {
		return AskResult{}, fmt.Errorf("%w: parent %s is in status %q", ErrParentNotActive, parentID, parent.Status)
	}

	now := time.Now().UTC()
	child.ParentID = parent.ID
	child.RootID = parent.RootID
	if child.BoardPath == "" {
		child.BoardPath = parent.BoardPath
	}
	if child.CreatedAt.IsZero() {
		child.CreatedAt = now
	}
	if child.UpdatedAt.IsZero() {
		child.UpdatedAt = now
	}

	if err := insertTicketTx(ctx, tx, child); err != nil {
		return AskResult{}, err
	}
	normChildTr := normalizeTransition(childTr, "", child.Status, child.CreatedAt)
	if err := insertTransitionTx(ctx, tx, child.ID, normChildTr); err != nil {
		return AskResult{}, err
	}

	parentFrom := parent.Status
	parent.Status = StatusWaitingResponse
	parent.WaitingForID = child.ID
	parent.UpdatedAt = now
	if err := updateTicketTx(ctx, tx, *parent); err != nil {
		return AskResult{}, err
	}
	normParentTr := normalizeTransition(parentTr, parentFrom, StatusWaitingResponse, now)
	if err := insertTransitionTx(ctx, tx, parent.ID, normParentTr); err != nil {
		return AskResult{}, err
	}

	parentHist, err := loadTransitionsQuerier(ctx, tx, parent.ID)
	if err != nil {
		return AskResult{}, err
	}
	parent.History = parentHist
	child.History = []StatusTransition{normChildTr}

	if err := tx.Commit(); err != nil {
		return AskResult{}, fmt.Errorf("commit ask tx: %w", err)
	}

	return AskResult{
		Parent: *parent,
		Child:  child,
	}, nil
}

func (s *sqliteStore) ResolveAndWakeParent(ctx context.Context, id string, res HandoffResolution, childTr, parentTr StatusTransition) (HandoffItem, *HandoffItem, error) {
	if !ValidSafeID(id) {
		return HandoffItem{}, nil, fmt.Errorf("%w: invalid id %q", ErrInvalidItem, id)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HandoffItem{}, nil, fmt.Errorf("begin resolve tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	item, err := getTicketQuerier(ctx, tx, id)
	if err != nil {
		return HandoffItem{}, nil, err
	}
	if err := ValidateStatusTransition(item.Status, StatusResolved); err != nil {
		return HandoffItem{}, nil, err
	}

	now := time.Now().UTC()
	if res.ResolvedAt.IsZero() {
		res.ResolvedAt = now
	}
	from := item.Status
	item.Status = StatusResolved
	resCopy := res
	item.Resolution = &resCopy
	item.UpdatedAt = now

	if err := updateTicketTx(ctx, tx, *item); err != nil {
		return HandoffItem{}, nil, err
	}
	normChildTr := normalizeTransition(childTr, from, StatusResolved, now)
	if err := insertTransitionTx(ctx, tx, item.ID, normChildTr); err != nil {
		return HandoffItem{}, nil, err
	}

	var wokenParent *HandoffItem
	if item.ParentID != "" {
		parent, pErr := getTicketQuerier(ctx, tx, item.ParentID)
		if pErr == nil && parent != nil && parent.Status == StatusWaitingResponse &&
			(parent.WaitingForID == "" || parent.WaitingForID == item.ID) {
			parentFrom := parent.Status
			parent.Status = StatusDelivered
			parent.WaitingForID = ""
			parent.UpdatedAt = now
			if err := updateTicketTx(ctx, tx, *parent); err != nil {
				return HandoffItem{}, nil, err
			}
			normParentTr := normalizeTransition(parentTr, parentFrom, StatusDelivered, now)
			if err := insertTransitionTx(ctx, tx, parent.ID, normParentTr); err != nil {
				return HandoffItem{}, nil, err
			}
			pHist, err := loadTransitionsQuerier(ctx, tx, parent.ID)
			if err != nil {
				return HandoffItem{}, nil, err
			}
			parent.History = pHist
			wokenParent = parent
		}
	}

	hist, err := loadTransitionsQuerier(ctx, tx, item.ID)
	if err != nil {
		return HandoffItem{}, nil, err
	}
	item.History = hist

	if err := tx.Commit(); err != nil {
		return HandoffItem{}, nil, fmt.Errorf("commit resolve tx: %w", err)
	}
	return *item, wokenParent, nil
}

func (s *sqliteStore) ClaimQueuedForMode(ctx context.Context, mode, sessionID string, tr StatusTransition) ([]HandoffItem, error) {
	normMode := strings.ToLower(strings.TrimSpace(mode))
	if normMode == "" {
		return nil, fmt.Errorf("%w: mode is required", ErrInvalidItem)
	}
	if !ValidSafeID(sessionID) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin claim tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	query := ticketSelectColumns + ` FROM handoff_tickets
WHERE status = ? AND LOWER(to_mode) = LOWER(?) AND (to_session_id IS NULL OR to_session_id = '')
ORDER BY created_at ASC, id ASC`

	rows, err := tx.QueryContext(ctx, query, string(StatusQueued), normMode)
	if err != nil {
		return nil, fmt.Errorf("query queued tickets: %w", err)
	}
	var queued []HandoffItem
	for rows.Next() {
		it, scanErr := scanTicket(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		queued = append(queued, it)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate queued tickets: %w", err)
	}
	_ = rows.Close()

	if len(queued) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return []HandoffItem{}, nil
	}

	now := time.Now().UTC()
	claimed := make([]HandoffItem, 0, len(queued))
	for _, it := range queued {
		from := it.Status
		it.Status = StatusDelivered
		it.To.SessionID = sessionID
		it.UpdatedAt = now
		if err := updateTicketTx(ctx, tx, it); err != nil {
			return nil, err
		}
		normTr := normalizeTransition(tr, from, StatusDelivered, now)
		if err := insertTransitionTx(ctx, tx, it.ID, normTr); err != nil {
			return nil, err
		}
		hist, err := loadTransitionsQuerier(ctx, tx, it.ID)
		if err != nil {
			return nil, err
		}
		it.History = hist
		claimed = append(claimed, it)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit claim tx: %w", err)
	}
	return claimed, nil
}

// --- SQLite internal helpers ---

const ticketSelectColumns = `SELECT
	id, root_id, parent_id, waiting_for_id, type, status,
	from_mode, from_session_id, to_mode, to_session_id,
	summary, details_json, references_json, targets_json, payload,
	resolution_json, reject_reason, board_path, created_at, updated_at`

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
		&resolutionJSON, &rejectReason, &it.BoardPath, &createdAt, &updatedAt,
	)
	if err != nil {
		return HandoffItem{}, err
	}

	it.ParentID = parentID.String
	it.WaitingForID = waitingForID.String
	it.Type = HandoffType(typeStr)
	it.Status = HandoffStatus(statusStr)
	it.From = HandoffNode{Mode: fromMode.String, SessionID: fromSessionID.String}
	it.To = HandoffNode{Mode: toMode.String, SessionID: toSessionID.String}
	it.Payload = payload.String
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
	resolution_json, reject_reason, board_path, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.RootID, nullString(item.ParentID), nullString(item.WaitingForID),
		string(item.Type), string(item.Status),
		nullString(item.From.Mode), nullString(item.From.SessionID),
		nullString(item.To.Mode), nullString(item.To.SessionID),
		item.Summary, detailsJSON, refsJSON, targetsJSON, nullString(item.Payload),
		resJSON, nullString(item.RejectReason), item.BoardPath,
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
	resolution_json = ?, reject_reason = ?, board_path = ?, updated_at = ?
WHERE id = ?`,
		item.RootID, nullString(item.ParentID), nullString(item.WaitingForID),
		string(item.Type), string(item.Status),
		nullString(item.From.Mode), nullString(item.From.SessionID),
		nullString(item.To.Mode), nullString(item.To.SessionID),
		item.Summary, detailsJSON, refsJSON, targetsJSON, nullString(item.Payload),
		resJSON, nullString(item.RejectReason), item.BoardPath,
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
