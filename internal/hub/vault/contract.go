package vault

// VaultRegistry defines the PLAN-owned persistence contract for registered vaults.
type VaultRegistry interface {
	// List returns all registered vaults ordered by Pinned descending, then LastOpenedAt descending.
	List() ([]VaultRecord, error)
	// Get returns a single registered vault by ID or os.ErrNotExist if not found.
	Get(id string) (*VaultRecord, error)
	// Register validates and stores a vault directory. If already registered, it updates metadata
	// idempotently and returns created=false.
	Register(path, name string, pinned bool) (record VaultRecord, created bool, err error)
	// Update applies a partial metadata patch (Name and/or Pinned) to a registered vault.
	Update(id string, patch VaultPatch) (VaultRecord, error)
	// Unregister removes a vault from the registry without touching files on disk.
	Unregister(id string) (bool, error)
	// Touch updates LastOpenedAt for a registered vault.
	Touch(id string) error
}
