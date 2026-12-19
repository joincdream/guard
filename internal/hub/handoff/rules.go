package handoff

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

var safeIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidType reports whether t is a supported handoff type.
func ValidType(t HandoffType) bool {
	switch t {
	case TypeTask, TypeVerify, TypeFix, TypeReview, TypeReply:
		return true
	default:
		return false
	}
}

// ValidStatus reports whether s is a supported v3, v2, or legacy v1 handoff status.
func ValidStatus(s HandoffStatus) bool {
	switch s {
	case StatusPendingApproval, StatusSent, StatusRejected,
		StatusQueued, StatusDelivered, StatusInProgress,
		StatusWaitingResponse, StatusResolved, StatusCancelled,
		StatusPending, StatusApproved, StatusAcked:
		return true
	default:
		return false
	}
}

// ValidThreadStatus reports whether s is a supported thread container status.
func ValidThreadStatus(s ThreadStatus) bool {
	return s == ThreadOpen || s == ThreadClosed
}

func isLegacyTerminalStatus(s HandoffStatus) bool {
	switch s {
	case StatusResolved, StatusRejected, StatusCancelled, StatusAcked:
		return true
	default:
		return false
	}
}

// IsHumanTarget reports whether m refers to the reserved human escalation target ("human" or "user").
func IsHumanTarget(m string) bool {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case ModeHuman, "user":
		return true
	default:
		return false
	}
}

// IsAutoApprovedItem reports whether item was approved automatically by HOTL (system(auto-approve)).
func IsAutoApprovedItem(item HandoffItem) bool {
	for _, tr := range item.History {
		if strings.EqualFold(strings.TrimSpace(tr.Actor), "system(auto-approve)") &&
			NormalizeLegacyStatus(tr.To, false) == StatusSent {
			return true
		}
	}
	return false
}

// ValidAgentMode reports whether m is a built-in supported agent session mode.
func ValidAgentMode(m string) bool {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case ModePlan, ModeDev, ModeTest, ModeAll:
		return true
	default:
		return false
	}
}

// IsKnownMode reports whether m matches a built-in agent mode or any mode in knownModes.
func IsKnownMode(m string, knownModes []string) bool {
	if ValidAgentMode(m) {
		return true
	}
	trimmed := strings.TrimSpace(m)
	if trimmed == "" {
		return false
	}
	for _, km := range knownModes {
		if strings.EqualFold(strings.TrimSpace(km), trimmed) {
			return true
		}
	}
	return false
}

// ValidSafeID reports whether id is a safe identifier without path traversal characters.
func ValidSafeID(id string) bool {
	if id == "" || id == "." || id == ".." || strings.Contains(id, "..") {
		return false
	}
	return safeIDPattern.MatchString(id)
}

// ParseTarget parses a CLI target string ("plan", "dev", "test", "all", or "<sessionId>").
func ParseTarget(raw string) (HandoffNode, error) {
	return ParseTargetWithModes(raw, nil)
}

// ParseTargetWithModes parses a CLI target string using built-in modes plus knownModes.
func ParseTargetWithModes(raw string, knownModes []string) (HandoffNode, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return HandoffNode{}, fmt.Errorf("%w: target is required", ErrInvalidItem)
	}

	lower := strings.ToLower(trimmed)
	if IsHumanTarget(lower) {
		return HandoffNode{
			Mode: ModeHuman,
		}, nil
	}
	if IsKnownMode(lower, knownModes) {
		return HandoffNode{
			Mode: lower,
		}, nil
	}

	if !ValidSafeID(trimmed) {
		return HandoffNode{}, fmt.Errorf("%w: invalid target session ID %q", ErrInvalidItem, trimmed)
	}
	return HandoffNode{
		SessionID: trimmed,
	}, nil
}

// ValidateAsTarget checks that the node represents a valid routing destination.
func (n HandoffNode) ValidateAsTarget() error {
	return n.ValidateAsTargetWithModes(nil)
}

// ValidateAsTargetWithModes checks that the node represents a valid routing destination
// against built-in modes and knownModes.
func (n HandoffNode) ValidateAsTargetWithModes(knownModes []string) error {
	mode := strings.ToLower(strings.TrimSpace(n.Mode))
	if mode == "" && n.SessionID == "" {
		return fmt.Errorf("%w: target must specify mode or session_id", ErrInvalidItem)
	}
	if mode != "" && !IsHumanTarget(mode) && !IsKnownMode(mode, knownModes) {
		return fmt.Errorf("%w: unsupported target mode %q", ErrInvalidItem, n.Mode)
	}
	if n.SessionID != "" && !ValidSafeID(n.SessionID) {
		return fmt.Errorf("%w: invalid target session_id %q", ErrInvalidItem, n.SessionID)
	}
	return nil
}

// ValidateAsSender checks that the sender node fields, if present, are well-formed.
func (n HandoffNode) ValidateAsSender() error {
	return n.ValidateAsSenderWithModes(nil)
}

// ValidateAsSenderWithModes checks that the sender node fields, if present, are well-formed
// against built-in modes and knownModes.
func (n HandoffNode) ValidateAsSenderWithModes(knownModes []string) error {
	mode := strings.ToLower(strings.TrimSpace(n.Mode))
	if mode != "" && !IsHumanTarget(mode) && !IsKnownMode(mode, knownModes) {
		return fmt.Errorf("%w: unsupported sender mode %q", ErrInvalidItem, n.Mode)
	}
	if n.SessionID != "" && !ValidSafeID(n.SessionID) {
		return fmt.Errorf("%w: invalid sender session_id %q", ErrInvalidItem, n.SessionID)
	}
	return nil
}

// Validate verifies all invariants of a HandoffItem before persistence.
func (item HandoffItem) Validate() error {
	return item.ValidateWithModes(nil)
}

// ValidateWithModes verifies all invariants of a HandoffItem, allowing modes in knownModes.
func (item HandoffItem) ValidateWithModes(knownModes []string) error {
	if item.ID != "" && !ValidSafeID(item.ID) {
		return fmt.Errorf("%w: invalid id %q", ErrInvalidItem, item.ID)
	}
	if item.RootID != "" && !ValidSafeID(item.RootID) {
		return fmt.Errorf("%w: invalid root_id %q", ErrInvalidItem, item.RootID)
	}
	if item.ParentID != "" && !ValidSafeID(item.ParentID) {
		return fmt.Errorf("%w: invalid parent_id %q", ErrInvalidItem, item.ParentID)
	}
	if !ValidType(item.Type) {
		return fmt.Errorf("%w: unsupported type %q", ErrInvalidItem, item.Type)
	}
	if !ValidStatus(item.Status) {
		return fmt.Errorf("%w: unsupported status %q", ErrInvalidItem, item.Status)
	}
	if err := item.From.ValidateAsSenderWithModes(knownModes); err != nil {
		return err
	}
	if err := item.To.ValidateAsTargetWithModes(knownModes); err != nil {
		return err
	}
	if strings.TrimSpace(item.Summary) == "" {
		return fmt.Errorf("%w: summary is required", ErrInvalidItem)
	}
	if len([]rune(strings.TrimSpace(item.ApproveComment))) > 2000 {
		return fmt.Errorf("%w: approve_comment must be at most 2000 characters", ErrInvalidItem)
	}
	for i, ref := range item.References {
		if strings.TrimSpace(ref) == "" {
			return fmt.Errorf("%w: references[%d] must not be empty", ErrInvalidItem, i)
		}
	}
	for i, target := range item.Targets {
		if strings.TrimSpace(target) == "" {
			return fmt.Errorf("%w: targets[%d] must not be empty", ErrInvalidItem, i)
		}
	}
	return nil
}

// GenerateID creates a collision-resistant handoff ticket identifier (e.g. hnd-20261129-a1b2c3d4).
func GenerateID(now time.Time) (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate handoff id: %w", err)
	}
	return fmt.Sprintf("hnd-%s-%s", now.UTC().Format("20060102"), hex.EncodeToString(buf[:])), nil
}

// NormalizeLegacyStatus maps v1/v2 handoff statuses to their v3 3-state equivalents.
func NormalizeLegacyStatus(raw HandoffStatus, _ bool) HandoffStatus {
	switch raw {
	case StatusPending, StatusPendingApproval:
		return StatusPendingApproval
	case StatusRejected:
		return StatusRejected
	case StatusSent, StatusApproved, StatusQueued, StatusDelivered,
		StatusInProgress, StatusWaitingResponse, StatusResolved, StatusAcked, StatusCancelled:
		return StatusSent
	default:
		return raw
	}
}

// ValidateStatusTransition enforces the v3 3-state Fire-and-Forget lifecycle:
// pending_approval -> sent | rejected (sent and rejected are immutable).
func ValidateStatusTransition(from, to HandoffStatus) error {
	if !ValidStatus(from) || !ValidStatus(to) {
		return fmt.Errorf("%w: %q -> %q", ErrInvalidTransition, from, to)
	}
	normFrom := NormalizeLegacyStatus(from, false)
	if normFrom == StatusPendingApproval {
		if to == StatusSent || to == StatusRejected {
			return nil
		}
	}
	return fmt.Errorf("%w: cannot transition from %q to %q", ErrInvalidTransition, from, to)
}

// ShouldApplyScopeLock reports whether delivering item to targetMode should bind AllowedWritePaths.
func ShouldApplyScopeLock(item HandoffItem, targetMode string, writableModes []string) bool {
	if item.Type != TypeTask && item.Type != TypeFix {
		return false
	}
	hasValidTarget := false
	for _, t := range item.Targets {
		if strings.TrimSpace(t) != "" {
			hasValidTarget = true
			break
		}
	}
	if !hasValidTarget {
		return false
	}
	normTarget := strings.ToLower(strings.TrimSpace(targetMode))
	if normTarget == "" {
		return false
	}
	if len(writableModes) > 0 {
		for _, wm := range writableModes {
			if strings.EqualFold(strings.TrimSpace(wm), normTarget) {
				return true
			}
		}
		return false
	}
	return normTarget == ModeDev || normTarget == ModeAll
}

// MigrateLegacyQueue migrates tickets from a v1 queue.json file into the v2 SQLite Store
// and Append-Only Markdown Board once (only if the store is currently empty).
// The legacy queue.json file is never modified or deleted.
func MigrateLegacyQueue(ctx context.Context, legacyQueuePath string, store Store, board BoardWriter) (int, error) {
	if store == nil {
		return 0, errors.New("store is required for migration")
	}
	if strings.TrimSpace(legacyQueuePath) == "" {
		return 0, nil
	}

	existing, err := store.List(ctx, ListFilter{})
	if err != nil {
		return 0, fmt.Errorf("check store before migration: %w", err)
	}
	if len(existing) > 0 {
		return 0, nil
	}

	data, err := os.ReadFile(legacyQueuePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("read legacy queue: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return 0, nil
	}

	var legacyItems []HandoffItem
	if err := json.Unmarshal(data, &legacyItems); err != nil {
		return 0, fmt.Errorf("parse legacy queue: %w", err)
	}

	rootByID := make(map[string]string, len(legacyItems))
	migrated := 0
	for _, it := range legacyItems {
		if strings.TrimSpace(it.ID) == "" || !ValidSafeID(it.ID) {
			continue
		}
		if strings.TrimSpace(it.Summary) == "" {
			continue
		}
		if !ValidType(it.Type) {
			it.Type = TypeTask
		}
		it.Status = NormalizeLegacyStatus(it.Status, strings.TrimSpace(it.To.SessionID) != "")
		if it.RootID == "" {
			if it.ParentID != "" {
				if parentRoot, ok := rootByID[it.ParentID]; ok {
					it.RootID = parentRoot
				} else {
					it.RootID = it.ParentID
				}
			} else {
				it.RootID = it.ID
			}
		}
		rootByID[it.ID] = it.RootID

		if it.BoardPath == "" && board != nil {
			if bp, bpErr := board.BoardPath(it.RootID); bpErr == nil {
				it.BoardPath = bp
			}
		}
		if it.CreatedAt.IsZero() {
			it.CreatedAt = time.Now().UTC()
		}
		if it.UpdatedAt.IsZero() {
			it.UpdatedAt = it.CreatedAt
		}

		initTr := StatusTransition{
			To:        it.Status,
			Actor:     "system",
			Note:      "migrated from legacy queue.json",
			Timestamp: it.UpdatedAt,
		}
		created, createErr := store.Create(ctx, it, initTr)
		if createErr != nil {
			return migrated, fmt.Errorf("migrate legacy item %s: %w", it.ID, createErr)
		}
		if board != nil {
			_, _ = board.Append(BoardEntry{
				Ticket:     created,
				EventLabel: strings.ToUpper(string(created.Type)) + " (MIGRATED)",
				Note:       "migrated from legacy queue.json",
				Timestamp:  created.CreatedAt,
			})
		}
		migrated++
	}

	return migrated, nil
}
