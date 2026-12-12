package schema

import (
	"errors"
	"strings"
	"time"
)

// VaultSource identifies how a vault was discovered by guard-web.
type VaultSource string

const (
	// VaultSourceDefault represents the startup default workspace bound to guard-web.
	VaultSourceDefault VaultSource = "default"
	// VaultSourceRegistered represents a vault persisted in ~/.guard/workspaces.json.
	VaultSourceRegistered VaultSource = "registered"
	// VaultSourceActiveSession represents a vault auto-discovered from live agent sessions.
	VaultSourceActiveSession VaultSource = "active_session"
)

// VaultSummary is the read model for a single workspace vault with live HOTL counts.
type VaultSummary struct {
	ID                   string      `json:"id"`
	Name                 string      `json:"name"`
	Path                 string      `json:"path"`
	Source               VaultSource `json:"source"`
	Pinned               bool        `json:"pinned"`
	IsDefault            bool        `json:"is_default"`
	Removable            bool        `json:"removable"`
	ActiveSessions       int         `json:"active_sessions"`
	BlockedSessions      int         `json:"blocked_sessions"`
	PendingApprovalCount int         `json:"pending_approval_count"`
	LastOpenedAt         *time.Time  `json:"last_opened_at,omitempty"`
}

// VaultListResponse is returned by GET /api/vaults and emitted via SSE vaults_updated.
type VaultListResponse struct {
	DefaultVaultID string         `json:"default_vault_id"`
	Vaults         []VaultSummary `json:"vaults"`
}

// RegisterVaultRequest is the payload for POST /api/vaults.
type RegisterVaultRequest struct {
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Pinned bool   `json:"pinned,omitempty"`
}

// Validate verifies required fields for registering a vault.
func (r RegisterVaultRequest) Validate() error {
	if strings.TrimSpace(r.Path) == "" {
		return errors.New("path is required")
	}
	return nil
}

// UpdateVaultRequest is the payload for PATCH /api/vaults/{id}.
type UpdateVaultRequest struct {
	Name   *string `json:"name,omitempty"`
	Pinned *bool   `json:"pinned,omitempty"`
}

// Validate verifies that at least one mutable metadata field is supplied.
func (r UpdateVaultRequest) Validate() error {
	if r.Name == nil && r.Pinned == nil {
		return errors.New("at least one of name or pinned is required")
	}
	return nil
}
