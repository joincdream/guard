//go:build contract_lock

package web_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/internal/api"
	"guard/internal/adapters/web/internal/middleware"
	"guard/internal/adapters/web/internal/service"
	"guard/internal/adapters/web/internal/storage"
)

// Compile-time constructor signature locks (PLAN-owned, DEV/TEST read-only).
// Signatures are defined in internal/adapters/web/contract/*.go (SSOT).
// Run `make contract-check-web` after Stage 2 to verify every layer constructor
// matches its contract function type without bypassing it.
var (
	// Storage constructors
	_ contract.NewHandoffRepoFunc     = storage.NewHandoffRepo
	_ contract.NewSessionRepoFunc     = storage.NewSessionRepo
	_ contract.NewPolicyRepoFunc      = storage.NewPolicyRepo
	_ contract.NewTrustPolicyRepoFunc = storage.NewTrustPolicyRepo
	_ contract.NewWorkflowRepoFunc    = storage.NewWorkflowRepo
	_ contract.NewSemanticsRepoFunc   = storage.NewSemanticsRepo
	_ contract.NewFileReaderFunc      = storage.NewFileReader
	_ contract.NewGitInspectorFunc    = storage.NewGitInspector
	_ contract.NewPresetRepoFunc      = storage.NewPresetRepo
	_ contract.NewVaultRepoFunc       = storage.NewVaultRepo

	// Service constructors
	_ contract.NewThreadServiceFunc             = service.NewThreadService
	_ contract.NewThreadServiceWithWorkflowFunc = service.NewThreadServiceWithWorkflow
	_ contract.NewThreadServiceWithReposFunc    = service.NewThreadServiceWithRepos
	_ contract.NewSessionServiceFunc            = service.NewSessionService
	_ contract.NewTrustPolicyServiceFunc        = service.NewTrustPolicyService
	_ contract.NewWorkflowServiceFunc           = service.NewWorkflowService
	_ contract.NewSemanticsServiceFunc          = service.NewSemanticsService
	_ contract.NewFileServiceFunc               = service.NewFileService
	_ contract.NewEventBrokerFunc               = service.NewEventBroker
	_ contract.NewEventBrokerWithWorkflowFunc   = service.NewEventBrokerWithWorkflow
	_ contract.NewPresetServiceFunc             = service.NewPresetService
	_ contract.NewVaultManagerFunc              = service.NewVaultManager

	// Middleware constructor
	_ contract.NewMiddlewareSetFunc = middleware.NewMiddlewareSet

	// API router constructor
	_ contract.NewRouterFunc = api.NewRouter

	// Root server constructor
	_ contract.NewServerFunc = web.NewServer
)

// TestWebInternalContractSurface enforces via Go AST inspection that DEV code under
// internal/adapters/web/internal/** does not introduce:
//  1. Unapproved exported symbols (only whitelisted constructors are allowed)
//  2. Shadow DTOs (any struct field carrying json: or yaml: tags outside contract/schema)
//  3. Hardcoded machine paths or default bind addresses
func TestWebInternalContractSurface(t *testing.T) {
	allowedExports := map[string]map[string]bool{
		"storage": {
			"NewHandoffRepo":     true,
			"NewSessionRepo":     true,
			"NewPolicyRepo":      true,
			"NewTrustPolicyRepo": true,
			"NewWorkflowRepo":    true,
			"NewSemanticsRepo":   true,
			"NewFileReader":      true,
			"NewGitInspector":    true,
			"NewPresetRepo":      true,
			"NewVaultRepo":       true,
		},
		"service": {
			"NewThreadService":             true,
			"NewThreadServiceWithWorkflow": true,
			"NewThreadServiceWithRepos":    true,
			"NewSessionService":            true,
			"NewTrustPolicyService":        true,
			"NewWorkflowService":           true,
			"NewSemanticsService":          true,
			"NewFileService":               true,
			"NewEventBroker":               true,
			"NewEventBrokerWithWorkflow":   true,
			"NewPresetService":             true,
			"NewVaultManager":              true,
		},
		"middleware": {
			"NewMiddlewareSet": true,
		},
		"api": {
			"NewRouter": true,
		},
	}

	forbiddenLiterals := []string{
		"/home/",
		"/Users/",
		"/mnt/",
		"127.0.0.1:8787",
	}

	fset := token.NewFileSet()
	for layer, whitelist := range allowedExports {
		dir := filepath.Join("internal", layer)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read layer dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			fullPath := filepath.Join(dir, entry.Name())
			file, err := parser.ParseFile(fset, fullPath, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}

			// 1. Whitelist exported top-level declarations (methods on unexported types
			// are allowed so concrete implementations can satisfy contract/stdlib interfaces).
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if d.Recv == nil && d.Name.IsExported() && !whitelist[d.Name.Name] {
						t.Errorf("%s: unapproved exported func %q (only contract constructors allowed)", fullPath, d.Name.Name)
					}
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						switch s := spec.(type) {
						case *ast.TypeSpec:
							if s.Name.IsExported() {
								t.Errorf("%s: unapproved exported type %q (DTOs/interfaces belong in contract/)", fullPath, s.Name.Name)
							}
						case *ast.ValueSpec:
							for _, name := range s.Names {
								if name.IsExported() {
									t.Errorf("%s: unapproved exported value %q (constants/errors belong in contract/)", fullPath, name.Name)
								}
							}
						}
					}
				}
			}

			// 2. Reject shadow DTO tags (json:/yaml:) and hardcoded paths/addresses.
			ast.Inspect(file, func(n ast.Node) bool {
				switch node := n.(type) {
				case *ast.Field:
					if node.Tag != nil {
						raw := node.Tag.Value
						if strings.Contains(raw, "json:") || strings.Contains(raw, "yaml:") {
							t.Errorf("%s: shadow DTO struct tag %s forbidden under web/internal/ (use contract/schema)", fullPath, raw)
						}
					}
				case *ast.BasicLit:
					if node.Kind == token.STRING {
						for _, bad := range forbiddenLiterals {
							if strings.Contains(node.Value, bad) {
								t.Errorf("%s: forbidden hardcoded literal %q in %s", fullPath, bad, node.Value)
							}
						}
					}
				}
				return true
			})
		}
	}
}
