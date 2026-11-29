package handoff

import (
	"context"

	"guard/internal/hub/session"
)

// Compile-time contract lock owned by PLAN (Read-Only for DEV).
var (
	// Constructor signature locks (must return interfaces; concrete structs stay unexported)
	_ func(string) (Store, error)                                                                                      = NewSQLiteStore
	_ func(string) (BoardWriter, error)                                                                                = NewMarkdownBoardWriter
	_ func(string, TemplateRenderer) (BoardWriter, error)                                                              = NewMarkdownBoardWriterWithRenderer
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy) (Coordinator, error)                   = NewCoordinator
	_ func(Store, BoardWriter, *session.Manager, string, []string, TrustPolicy, TemplateRenderer) (Coordinator, error) = NewCoordinatorWithRenderer
	_ func(Coordinator, string) (Watcher, error)                                                                       = NewWatcher
	_ func([]string) (TemplateRenderer, error)                                                                         = NewTemplateRenderer

	// Package-level pure function signature locks
	_ func(HandoffStatus, HandoffStatus) error                       = ValidateStatusTransition
	_ func(HandoffStatus, bool) HandoffStatus                        = NormalizeLegacyStatus
	_ func(HandoffItem, bool) (string, error)                        = FormatEnvelope
	_ func(HandoffItem, string, []string) bool                       = ShouldApplyScopeLock
	_ func(context.Context, string, Store, BoardWriter) (int, error) = MigrateLegacyQueue
	_ func() map[string]string                                       = DefaultTemplateFiles
)
