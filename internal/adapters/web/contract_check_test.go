//go:build contract_lock

package web_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"guard/internal/adapters/web"
	"guard/internal/adapters/web/contract"
	"guard/internal/adapters/web/internal/api"
	"guard/internal/adapters/web/internal/middleware"
	"guard/internal/adapters/web/internal/service"
	"guard/internal/adapters/web/internal/storage"
	"guard/internal/hub/handoff"
	"guard/internal/hub/session"
)

// Compile-time constructor signature locks (PLAN-owned, DEV/TEST read-only).
// Run `make contract-check-web` after Stage 2 to verify every layer constructor
// returns the exact contract interface without bypassing it.
var (
	// Storage constructors
	_ func(handoff.Coordinator) contract.HandoffRepo = storage.NewHandoffRepo
	_ func(*session.Manager) contract.SessionRepo    = storage.NewSessionRepo
	_ func() contract.PolicyRepo                     = storage.NewPolicyRepo
	_ func(string) contract.FileReader               = storage.NewFileReader
	_ func(string) contract.GitInspector             = storage.NewGitInspector

	// Service constructors
	_ func(string, contract.HandoffRepo, contract.SessionRepo, contract.FileReader, contract.GitInspector, contract.EventBroker) contract.ThreadService = service.NewThreadService
	_ func(string, contract.SessionRepo, contract.HandoffRepo, contract.PolicyRepo, contract.EventBroker) contract.SessionService                       = service.NewSessionService
	_ func(contract.FileReader) contract.FileService                                                                                                    = service.NewFileService
	_ func(contract.HandoffRepo, contract.SessionRepo, time.Duration, *slog.Logger) contract.EventBroker                                                = service.NewEventBroker

	// Middleware constructor
	_ func(*slog.Logger) contract.MiddlewareSet = middleware.NewMiddlewareSet

	// API router constructor
	_ func(contract.RouterConfig) http.Handler = api.NewRouter

	// Root server constructor
	_ func(contract.ServerConfig) (contract.Server, error) = web.NewServer
)

// TestWebInternalContractSurface enforces via Go AST inspection that DEV code under
// internal/adapters/web/internal/** does not introduce:
//  1. Unapproved exported symbols (only whitelisted constructors are allowed)
//  2. Shadow DTOs (any struct field carrying json: or yaml: tags outside contract/schema)
//  3. Hardcoded machine paths or default bind addresses
func TestWebInternalContractSurface(t *testing.T) {
	allowedExports := map[string]map[string]bool{
		"storage": {
			"NewHandoffRepo":  true,
			"NewSessionRepo":  true,
			"NewPolicyRepo":   true,
			"NewFileReader":   true,
			"NewGitInspector": true,
		},
		"service": {
			"NewThreadService":  true,
			"NewSessionService": true,
			"NewFileService":    true,
			"NewEventBroker":    true,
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

			// 1. Whitelist exported top-level declarations and methods.
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if d.Name.IsExported() {
						if d.Recv != nil || !whitelist[d.Name.Name] {
							t.Errorf("%s: unapproved exported func/method %q (only contract constructors allowed)", fullPath, d.Name.Name)
						}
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
