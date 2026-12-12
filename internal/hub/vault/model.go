// Package vault manages the persistent Obsidian-style workspace (vault) registry
// stored under ~/.guard/workspaces.json.
package vault

import (
	"errors"
	"time"
)

// ErrInvalidVaultPath indicates a vault path is empty, non-existent, not a directory,
// or points to a protected filesystem root (e.g. "/").
var ErrInvalidVaultPath = errors.New("invalid vault path")

// VaultRecord represents a registered workspace entry persisted in ~/.guard/workspaces.json.
type VaultRecord struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	Pinned       bool      `json:"pinned"`
	AddedAt      time.Time `json:"added_at"`
	LastOpenedAt time.Time `json:"last_opened_at"`
}

// VaultPatch carries optional metadata updates for an existing vault record.
// Path is immutable because VaultRecord.ID is deterministically derived from Path.
type VaultPatch struct {
	Name   *string
	Pinned *bool
}
