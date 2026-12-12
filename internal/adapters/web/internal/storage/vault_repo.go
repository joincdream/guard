package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"guard/internal/adapters/web/contract"
	"guard/internal/hub/session"
	"guard/internal/hub/vault"
)

type vaultRepo struct {
	reg *vault.Registry
}

var _ contract.VaultRepo = (*vaultRepo)(nil)

// NewVaultRepo creates a contract.VaultRepo backed by internal/hub/vault.Registry.
func NewVaultRepo(registryPath string) contract.VaultRepo {
	return &vaultRepo{
		reg: vault.NewRegistry(registryPath),
	}
}

func (r *vaultRepo) VaultID(path string) string {
	return vault.VaultID(path)
}

func (r *vaultRepo) NormalizePath(path string) string {
	return session.NormalizeWorkspace(path)
}

func (r *vaultRepo) HasHandoffStore(workspaceRoot string) bool {
	canonical := session.NormalizeWorkspace(workspaceRoot)
	if canonical == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(canonical, ".guard", "state.db"))
	return err == nil && !info.IsDir()
}

func (r *vaultRepo) List(ctx context.Context) ([]contract.VaultEntry, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	records, err := r.reg.List()
	if err != nil {
		return nil, mapVaultErr(err)
	}
	out := make([]contract.VaultEntry, 0, len(records))
	for _, rec := range records {
		out = append(out, toContractVaultEntry(rec))
	}
	return out, nil
}

func (r *vaultRepo) Get(ctx context.Context, id string) (*contract.VaultEntry, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	rec, err := r.reg.Get(id)
	if err != nil {
		return nil, mapVaultErr(err)
	}
	entry := toContractVaultEntry(*rec)
	return &entry, nil
}

func (r *vaultRepo) Register(ctx context.Context, path, name string, pinned bool) (contract.VaultEntry, bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return contract.VaultEntry{}, false, err
		}
	}
	rec, created, err := r.reg.Register(path, name, pinned)
	if err != nil {
		return contract.VaultEntry{}, false, mapVaultErr(err)
	}
	return toContractVaultEntry(rec), created, nil
}

func (r *vaultRepo) Update(ctx context.Context, id string, name *string, pinned *bool) (contract.VaultEntry, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return contract.VaultEntry{}, err
		}
	}
	rec, err := r.reg.Update(id, vault.VaultPatch{
		Name:   name,
		Pinned: pinned,
	})
	if err != nil {
		return contract.VaultEntry{}, mapVaultErr(err)
	}
	return toContractVaultEntry(rec), nil
}

func (r *vaultRepo) Unregister(ctx context.Context, id string) (bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return false, err
		}
	}
	removed, err := r.reg.Unregister(id)
	if err != nil {
		return false, mapVaultErr(err)
	}
	return removed, nil
}

func (r *vaultRepo) Touch(ctx context.Context, id string) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return mapVaultErr(r.reg.Touch(id))
}

func toContractVaultEntry(rec vault.VaultRecord) contract.VaultEntry {
	return contract.VaultEntry{
		ID:           rec.ID,
		Name:         rec.Name,
		Path:         rec.Path,
		Pinned:       rec.Pinned,
		AddedAt:      rec.AddedAt,
		LastOpenedAt: rec.LastOpenedAt,
	}
}

func mapVaultErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, vault.ErrInvalidVaultPath) {
		return fmt.Errorf("%w: %v", contract.ErrInvalidInput, err)
	}
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %v", contract.ErrNotFound, err)
	}
	return err
}
