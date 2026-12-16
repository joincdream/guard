package schema

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

var safePresetModePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ApprovePreset represents a reusable operator approve comment scoped by handoff route.
// FromMode and ToMode accept lowercase safe mode identifiers or "*" (wildcard).
type ApprovePreset struct {
	ID        string    `json:"id"`
	FromMode  string    `json:"from_mode"`
	ToMode    string    `json:"to_mode"`
	Comment   string    `json:"comment"`
	AutoApply bool      `json:"auto_apply"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ApprovePresetFile is the on-disk JSON envelope serialized directly by storage.presetRepo
// (reused from contract/schema to avoid shadow DTOs under web/internal/).
type ApprovePresetFile struct {
	Version int             `json:"version"`
	Presets []ApprovePreset `json:"presets"`
}

// ApprovePresetListResponse wraps the list of saved approve comment presets.
type ApprovePresetListResponse struct {
	Presets []ApprovePreset `json:"presets"`
}

// SaveApprovePresetRequest is the payload for POST /api/approve-presets.
type SaveApprovePresetRequest struct {
	FromMode  string `json:"from_mode,omitempty"`
	ToMode    string `json:"to_mode,omitempty"`
	Comment   string `json:"comment"`
	AutoApply *bool  `json:"auto_apply,omitempty"`
}

// NormalizePresetMode trims and lowercases a mode scope, defaulting empty values to "*".
func NormalizePresetMode(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "*"
	}
	return trimmed
}

// Validate checks required comment and safe mode scope constraints on SaveApprovePresetRequest.
func (r SaveApprovePresetRequest) Validate() error {
	comment := strings.TrimSpace(r.Comment)
	if comment == "" {
		return errors.New("comment is required")
	}
	if len([]rune(comment)) > 2000 {
		return errors.New("comment must be at most 2000 characters")
	}
	fromMode := NormalizePresetMode(r.FromMode)
	if fromMode != "*" && !safePresetModePattern.MatchString(fromMode) {
		return errors.New("from_mode must be '*' or a lowercase safe mode identifier")
	}
	toMode := NormalizePresetMode(r.ToMode)
	if toMode != "*" && !safePresetModePattern.MatchString(toMode) {
		return errors.New("to_mode must be '*' or a lowercase safe mode identifier")
	}
	return nil
}
