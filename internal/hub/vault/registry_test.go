package vault_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"guard/internal/hub/vault"
)

func TestVaultID_DeterministicAndNormalized(t *testing.T) {
	if got := vault.VaultID(""); got != "" {
		t.Fatalf("VaultID(empty) = %q, want empty", got)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)

	realDir := filepath.Join(home, "proj-alpha")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	linkDir := filepath.Join(home, "proj-alpha-link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	idReal := vault.VaultID(realDir)
	idLink := vault.VaultID(linkDir)
	idTilde := vault.VaultID("~/proj-alpha")

	if len(idReal) != 12 {
		t.Fatalf("VaultID length = %d (%q), want 12", len(idReal), idReal)
	}
	if idReal != idLink || idReal != idTilde {
		t.Errorf("VaultID mismatch: real=%q link=%q tilde=%q", idReal, idLink, idTilde)
	}
}

func TestRegistry_CRUD_Idempotency_Validation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	regPath := filepath.Join(t.TempDir(), "workspaces.json")
	reg := vault.NewRegistry(regPath)

	// Empty list before file exists.
	list, err := reg.List()
	if err != nil {
		t.Fatalf("List empty: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 vaults, got %d", len(list))
	}

	// Validation errors: empty, non-existent, regular file, system root "/".
	regularFile := filepath.Join(home, "not-a-dir.txt")
	if err := os.WriteFile(regularFile, []byte("hi"), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
	for _, bad := range []string{"", "   ", "/", filepath.Join(home, "does-not-exist"), regularFile} {
		if _, _, err := reg.Register(bad, "", false); !errors.Is(err, vault.ErrInvalidVaultPath) {
			t.Errorf("Register(%q) err = %v, want ErrInvalidVaultPath", bad, err)
		}
	}

	// Register valid project via tilde path.
	projA := filepath.Join(home, "alpha")
	projB := filepath.Join(home, "beta")
	for _, d := range []string{projA, projB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	recA, created, err := reg.Register("~/alpha", "", false)
	if err != nil {
		t.Fatalf("Register alpha: %v", err)
	}
	if !created {
		t.Fatalf("expected created=true for alpha")
	}
	if recA.Name != "alpha" || recA.ID != vault.VaultID(projA) {
		t.Errorf("unexpected recA: %+v", recA)
	}

	// Idempotent re-register via symlink updates metadata and returns created=false.
	linkA := filepath.Join(home, "alpha-sym")
	if err := os.Symlink(projA, linkA); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	recA2, created2, err := reg.Register(linkA, "Alpha Custom", true)
	if err != nil {
		t.Fatalf("re-Register alpha: %v", err)
	}
	if created2 {
		t.Errorf("expected created=false on idempotent re-register")
	}
	if recA2.ID != recA.ID || recA2.Name != "Alpha Custom" || !recA2.Pinned {
		t.Errorf("unexpected re-registered recA2: %+v", recA2)
	}

	// Register beta (unpinned, newer).
	time.Sleep(5 * time.Millisecond)
	recB, createdB, err := reg.Register(projB, "Beta", false)
	if err != nil || !createdB {
		t.Fatalf("Register beta: rec=%+v created=%v err=%v", recB, createdB, err)
	}

	// List order: Pinned first (alpha), then LastOpenedAt DESC (beta).
	list, err = reg.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("List len=%d err=%v", len(list), err)
	}
	if list[0].ID != recA.ID || list[1].ID != recB.ID {
		t.Errorf("unexpected order: got [%s, %s], want [%s, %s]", list[0].ID, list[1].ID, recA.ID, recB.ID)
	}

	// Get existing & missing.
	gotA, err := reg.Get(recA.ID)
	if err != nil || gotA.Name != "Alpha Custom" {
		t.Fatalf("Get(alpha) = %+v, err=%v", gotA, err)
	}
	if _, err := reg.Get("nonexistent00"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Get(missing) err = %v, want os.ErrNotExist", err)
	}

	// Update: blank name restores filepath.Base(Path), Pinned toggles false.
	blank := "   "
	unpin := false
	updatedA, err := reg.Update(recA.ID, vault.VaultPatch{Name: &blank, Pinned: &unpin})
	if err != nil {
		t.Fatalf("Update alpha: %v", err)
	}
	if updatedA.Name != "alpha" || updatedA.Pinned || updatedA.Path != recA.Path {
		t.Errorf("unexpected updatedA: %+v", updatedA)
	}
	if _, err := reg.Update("nonexistent00", vault.VaultPatch{Pinned: &unpin}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Update(missing) err = %v, want os.ErrNotExist", err)
	}

	// Touch updates LastOpenedAt.
	beforeTouch := updatedA.LastOpenedAt
	time.Sleep(5 * time.Millisecond)
	if err := reg.Touch(recA.ID); err != nil {
		t.Fatalf("Touch: %v", err)
	}
	afterTouch, err := reg.Get(recA.ID)
	if err != nil || !afterTouch.LastOpenedAt.After(beforeTouch) {
		t.Errorf("expected LastOpenedAt to advance: before=%v after=%v err=%v", beforeTouch, afterTouch, err)
	}

	// Unregister removes from registry without touching directory on disk.
	removed, err := reg.Unregister(recA.ID)
	if err != nil || !removed {
		t.Fatalf("Unregister(alpha) removed=%v err=%v", removed, err)
	}
	if _, err := os.Stat(projA); err != nil {
		t.Errorf("Unregister must NOT delete directory on disk: %v", err)
	}
	removedAgain, err := reg.Unregister(recA.ID)
	if err != nil || removedAgain {
		t.Errorf("second Unregister removed=%v err=%v, want false, nil", removedAgain, err)
	}
}
