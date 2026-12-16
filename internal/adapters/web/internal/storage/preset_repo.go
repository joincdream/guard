package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/contract/schema"
)

const (
	approvePresetFileVersion = 2
	maxApprovePresets        = 50
)

type presetRepo struct {
	mu       sync.Mutex
	filePath string
}

var _ contract.PresetRepo = (*presetRepo)(nil)

// NewPresetRepo creates a contract.PresetRepo persisted as atomic JSON at filePath.
func NewPresetRepo(filePath string) contract.PresetRepo {
	return &presetRepo{filePath: strings.TrimSpace(filePath)}
}

func (r *presetRepo) List(ctx context.Context) ([]schema.ApprovePreset, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	presets, err := r.loadLocked()
	if err != nil {
		return nil, err
	}
	sortPresetsDesc(presets)
	return presets, nil
}

func (r *presetRepo) Save(ctx context.Context, req schema.SaveApprovePresetRequest) (schema.ApprovePreset, error) {
	if err := ctx.Err(); err != nil {
		return schema.ApprovePreset{}, err
	}
	if err := req.Validate(); err != nil {
		return schema.ApprovePreset{}, fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}

	fromMode := schema.NormalizePresetMode(req.FromMode)
	toMode := schema.NormalizePresetMode(req.ToMode)
	comment := strings.TrimSpace(req.Comment)
	autoApply := true
	if req.AutoApply != nil {
		autoApply = *req.AutoApply
	}
	now := time.Now().UTC()

	r.mu.Lock()
	defer r.mu.Unlock()

	presets, err := r.loadLocked()
	if err != nil {
		return schema.ApprovePreset{}, err
	}

	if autoApply {
		clearScopeAutoApply(presets, fromMode, toMode)
	}

	presets, saved, err := upsertPreset(presets, fromMode, toMode, comment, autoApply, now)
	if err != nil {
		return schema.ApprovePreset{}, err
	}

	sortPresetsDesc(presets)
	if len(presets) > maxApprovePresets {
		presets = presets[:maxApprovePresets]
	}

	if err := r.writeAtomicLocked(presets); err != nil {
		return schema.ApprovePreset{}, err
	}
	return saved, nil
}

func (r *presetRepo) Delete(ctx context.Context, id string) (schema.DeleteResponse, error) {
	if err := ctx.Err(); err != nil {
		return schema.DeleteResponse{}, err
	}
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return schema.DeleteResponse{}, fmt.Errorf("%w: preset id is required", contract.ErrInvalidInput)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	presets, err := r.loadLocked()
	if err != nil {
		return schema.DeleteResponse{}, err
	}

	idx := -1
	for i := range presets {
		if presets[i].ID == trimmed {
			idx = i
			break
		}
	}
	if idx < 0 {
		return schema.DeleteResponse{}, fmt.Errorf("%w: preset %s", contract.ErrNotFound, trimmed)
	}

	next := make([]schema.ApprovePreset, 0, len(presets)-1)
	next = append(next, presets[:idx]...)
	next = append(next, presets[idx+1:]...)

	if err := r.writeAtomicLocked(next); err != nil {
		return schema.DeleteResponse{}, err
	}
	return schema.DeleteResponse{DeletedID: trimmed}, nil
}

func (r *presetRepo) loadLocked() ([]schema.ApprovePreset, error) {
	if r.filePath == "" {
		return nil, fmt.Errorf("%w: approve presets path is empty", contract.ErrInvalidInput)
	}

	raw, err := os.ReadFile(r.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []schema.ApprovePreset{}, nil
		}
		return nil, fmt.Errorf("read approve presets file: %w", err)
	}

	var file schema.ApprovePresetFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("parse approve presets file: %w", err)
	}
	if file.Presets == nil {
		return []schema.ApprovePreset{}, nil
	}
	out := make([]schema.ApprovePreset, len(file.Presets))
	copy(out, file.Presets)
	if file.Version < approvePresetFileVersion {
		normalizeLegacyAutoApply(out)
	}
	return out, nil
}

func normalizeLegacyAutoApply(presets []schema.ApprovePreset) {
	sortPresetsDesc(presets)
	scopeHasDefault := make(map[string]bool)
	for i := range presets {
		from := schema.NormalizePresetMode(presets[i].FromMode)
		to := schema.NormalizePresetMode(presets[i].ToMode)
		if from == "*" && to == "*" {
			continue
		}
		if presets[i].AutoApply {
			scopeHasDefault[from+"->"+to] = true
		}
	}
	for i := range presets {
		from := schema.NormalizePresetMode(presets[i].FromMode)
		to := schema.NormalizePresetMode(presets[i].ToMode)
		if from == "*" && to == "*" {
			continue
		}
		key := from + "->" + to
		if !scopeHasDefault[key] {
			presets[i].AutoApply = true
			scopeHasDefault[key] = true
		}
	}
}

func (r *presetRepo) writeAtomicLocked(presets []schema.ApprovePreset) (retErr error) {
	if r.filePath == "" {
		return fmt.Errorf("%w: approve presets path is empty", contract.ErrInvalidInput)
	}
	if presets == nil {
		presets = []schema.ApprovePreset{}
	}

	dir := filepath.Dir(r.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create approve presets dir: %w", err)
	}

	payload, err := json.MarshalIndent(schema.ApprovePresetFile{
		Version: approvePresetFileVersion,
		Presets: presets,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal approve presets: %w", err)
	}
	payload = append(payload, '\n')

	tmpPath, err := writeTempPresetFile(dir, payload)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpPath, r.filePath); err != nil {
		if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return errors.Join(fmt.Errorf("rename temp presets file: %w", err), fmt.Errorf("remove temp presets file: %w", rmErr))
		}
		return fmt.Errorf("rename temp presets file: %w", err)
	}
	return nil
}

func writeTempPresetFile(dir string, payload []byte) (tmpPath string, retErr error) {
	tmp, err := os.CreateTemp(dir, ".approve-presets-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp presets file: %w", err)
	}
	tmpPath = tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && retErr == nil {
				retErr = fmt.Errorf("remove temp presets file: %w", rmErr)
			}
		}
	}()

	closeWithErr := func(base error) error {
		if cerr := tmp.Close(); cerr != nil {
			return errors.Join(base, fmt.Errorf("close temp presets file: %w", cerr))
		}
		return base
	}

	if err := tmp.Chmod(0o600); err != nil {
		return "", closeWithErr(fmt.Errorf("chmod temp presets file: %w", err))
	}
	if _, err := tmp.Write(payload); err != nil {
		return "", closeWithErr(fmt.Errorf("write temp presets file: %w", err))
	}
	if err := tmp.Sync(); err != nil {
		return "", closeWithErr(fmt.Errorf("sync temp presets file: %w", err))
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close temp presets file: %w", err)
	}
	cleanup = false
	return tmpPath, nil
}

func clearScopeAutoApply(presets []schema.ApprovePreset, fromMode, toMode string) {
	for i := range presets {
		if schema.NormalizePresetMode(presets[i].FromMode) == fromMode &&
			schema.NormalizePresetMode(presets[i].ToMode) == toMode {
			presets[i].AutoApply = false
		}
	}
}

func upsertPreset(
	presets []schema.ApprovePreset,
	fromMode, toMode, comment string,
	autoApply bool,
	now time.Time,
) ([]schema.ApprovePreset, schema.ApprovePreset, error) {
	for i := range presets {
		if schema.NormalizePresetMode(presets[i].FromMode) == fromMode &&
			schema.NormalizePresetMode(presets[i].ToMode) == toMode &&
			presets[i].Comment == comment {
			presets[i].FromMode = fromMode
			presets[i].ToMode = toMode
			presets[i].AutoApply = autoApply
			presets[i].UpdatedAt = now
			return presets, presets[i], nil
		}
	}
	id, err := generatePresetID(now)
	if err != nil {
		return nil, schema.ApprovePreset{}, fmt.Errorf("generate preset id: %w", err)
	}
	saved := schema.ApprovePreset{
		ID:        id,
		FromMode:  fromMode,
		ToMode:    toMode,
		Comment:   comment,
		AutoApply: autoApply,
		UpdatedAt: now,
	}
	return append(presets, saved), saved, nil
}

func sortPresetsDesc(presets []schema.ApprovePreset) {
	sort.Slice(presets, func(i, j int) bool {
		if !presets[i].UpdatedAt.Equal(presets[j].UpdatedAt) {
			return presets[i].UpdatedAt.After(presets[j].UpdatedAt)
		}
		return presets[i].ID > presets[j].ID
	})
}

func generatePresetID(now time.Time) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("preset-%s-%s", now.UTC().Format("20060102"), hex.EncodeToString(b[:])), nil
}
