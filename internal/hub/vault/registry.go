package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"guard/internal/hub/session"
)

// VaultID returns the deterministic 12-character hex vault identifier for path.
// An empty path returns "".
func VaultID(path string) string {
	canonical := session.NormalizeWorkspace(path)
	if canonical == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])[:12]
}

// DefaultRegistryPath returns the default vault registry path (~/.guard/workspaces.json).
func DefaultRegistryPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "guard-workspaces.json")
	}
	return filepath.Join(home, ".guard", "workspaces.json")
}

// Registry persists workspace vaults in a local JSON file with atomic writes.
type Registry struct {
	mu       sync.Mutex
	filePath string
}

var _ VaultRegistry = (*Registry)(nil)

// NewRegistry creates a Registry backed by filePath. If filePath is empty, DefaultRegistryPath() is used.
func NewRegistry(filePath string) *Registry {
	fp := strings.TrimSpace(filePath)
	if fp == "" {
		fp = DefaultRegistryPath()
	}
	return &Registry{filePath: fp}
}

// List returns all registered vaults ordered by Pinned descending, then LastOpenedAt descending.
func (r *Registry) List() ([]VaultRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	records, err := r.loadLocked()
	if err != nil {
		return nil, err
	}
	sortVaultRecords(records)
	return records, nil
}

// Get returns a single registered vault by ID or os.ErrNotExist if not found.
func (r *Registry) Get(id string) (*VaultRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	target := strings.TrimSpace(id)
	if target == "" {
		return nil, os.ErrNotExist
	}
	records, err := r.loadLocked()
	if err != nil {
		return nil, err
	}
	for i := range records {
		if records[i].ID == target {
			cp := records[i]
			return &cp, nil
		}
	}
	return nil, os.ErrNotExist
}

// Register validates and persists a vault directory.
// If the canonical path is already registered, its metadata is updated idempotently (created=false).
func (r *Registry) Register(path, name string, pinned bool) (VaultRecord, bool, error) {
	canonical := session.NormalizeWorkspace(path)
	if canonical == "" || isProtectedRoot(canonical) {
		return VaultRecord{}, false, fmt.Errorf("%w: %q", ErrInvalidVaultPath, path)
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return VaultRecord{}, false, fmt.Errorf("%w: directory not found: %q", ErrInvalidVaultPath, canonical)
	}

	id := VaultID(canonical)
	trimmedName := strings.TrimSpace(name)
	displayName := trimmedName
	if displayName == "" {
		displayName = filepath.Base(canonical)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	records, err := r.loadLocked()
	if err != nil {
		return VaultRecord{}, false, err
	}

	now := time.Now().UTC()
	for i := range records {
		if records[i].ID == id {
			records[i].Path = canonical
			if trimmedName != "" {
				records[i].Name = trimmedName
			} else if strings.TrimSpace(records[i].Name) == "" {
				records[i].Name = displayName
			}
			records[i].Pinned = pinned
			records[i].LastOpenedAt = now
			updated := records[i]
			if err := r.saveLocked(records); err != nil {
				return VaultRecord{}, false, err
			}
			return updated, false, nil
		}
	}

	rec := VaultRecord{
		ID:           id,
		Name:         displayName,
		Path:         canonical,
		Pinned:       pinned,
		AddedAt:      now,
		LastOpenedAt: now,
	}
	records = append(records, rec)
	if err := r.saveLocked(records); err != nil {
		return VaultRecord{}, false, err
	}
	return rec, true, nil
}

// Update applies a partial metadata patch (Name and/or Pinned) to a registered vault.
func (r *Registry) Update(id string, patch VaultPatch) (VaultRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	target := strings.TrimSpace(id)
	if target == "" {
		return VaultRecord{}, os.ErrNotExist
	}

	records, err := r.loadLocked()
	if err != nil {
		return VaultRecord{}, err
	}

	for i := range records {
		if records[i].ID != target {
			continue
		}
		if patch.Name != nil {
			trimmed := strings.TrimSpace(*patch.Name)
			if trimmed == "" {
				records[i].Name = filepath.Base(records[i].Path)
			} else {
				records[i].Name = trimmed
			}
		}
		if patch.Pinned != nil {
			records[i].Pinned = *patch.Pinned
		}
		updated := records[i]
		if err := r.saveLocked(records); err != nil {
			return VaultRecord{}, err
		}
		return updated, nil
	}
	return VaultRecord{}, os.ErrNotExist
}

// Unregister removes a vault from the registry without touching files on disk.
func (r *Registry) Unregister(id string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	target := strings.TrimSpace(id)
	if target == "" {
		return false, nil
	}

	records, err := r.loadLocked()
	if err != nil {
		return false, err
	}

	filtered := make([]VaultRecord, 0, len(records))
	removed := false
	for _, rec := range records {
		if rec.ID == target {
			removed = true
			continue
		}
		filtered = append(filtered, rec)
	}
	if !removed {
		return false, nil
	}
	if err := r.saveLocked(filtered); err != nil {
		return false, err
	}
	return true, nil
}

// Touch updates LastOpenedAt for a registered vault.
func (r *Registry) Touch(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	target := strings.TrimSpace(id)
	if target == "" {
		return os.ErrNotExist
	}

	records, err := r.loadLocked()
	if err != nil {
		return err
	}
	for i := range records {
		if records[i].ID == target {
			records[i].LastOpenedAt = time.Now().UTC()
			return r.saveLocked(records)
		}
	}
	return os.ErrNotExist
}

func (r *Registry) loadLocked() ([]VaultRecord, error) {
	data, err := os.ReadFile(r.filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return []VaultRecord{}, nil
		}
		return nil, fmt.Errorf("read vault registry: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return []VaultRecord{}, nil
	}
	var records []VaultRecord
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("unmarshal vault registry: %w", err)
	}
	if records == nil {
		records = []VaultRecord{}
	}
	return records, nil
}

func (r *Registry) saveLocked(records []VaultRecord) error {
	dir := filepath.Dir(r.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create vault registry dir: %w", err)
	}

	sortVaultRecords(records)

	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal vault registry: %w", err)
	}
	data = append(data, '\n')

	tmpFile, err := os.CreateTemp(dir, ".workspaces-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp vault registry: %w", err)
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp vault registry: %w", err)
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp vault registry: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp vault registry: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp vault registry: %w", err)
	}
	if err := os.Rename(tmpPath, r.filePath); err != nil {
		return fmt.Errorf("rename temp vault registry: %w", err)
	}
	cleanup = false
	return nil
}

func sortVaultRecords(records []VaultRecord) {
	sort.Slice(records, func(i, j int) bool {
		if records[i].Pinned != records[j].Pinned {
			return records[i].Pinned
		}
		if !records[i].LastOpenedAt.Equal(records[j].LastOpenedAt) {
			return records[i].LastOpenedAt.After(records[j].LastOpenedAt)
		}
		return records[i].ID < records[j].ID
	})
}

func isProtectedRoot(canonical string) bool {
	cleaned := filepath.Clean(canonical)
	return cleaned == string(filepath.Separator) || filepath.Dir(cleaned) == cleaned
}
