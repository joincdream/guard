package contract

import "net/http"

// RouterConfig supplies all service interfaces and middlewares required by the API router.
type RouterConfig struct {
	Vaults        VaultManager
	Threads       ThreadService
	Sessions      SessionService
	TrustPolicy   TrustPolicyService
	Workflow      WorkflowService
	Semantics     SemanticsService
	Files         FileService
	Presets       PresetService
	Events        EventBroker
	Middlewares   MiddlewareSet
	StaticHandler http.Handler
}

// NewRouterFunc is the constructor contract for internal/adapters/web/internal/api.
// NewRouter is the only exported symbol allowed in the api package.
type NewRouterFunc func(cfg RouterConfig) http.Handler
