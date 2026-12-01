package contract

import "net/http"

// RouterConfig supplies all service interfaces and middlewares required by the API router.
type RouterConfig struct {
	Threads       ThreadService
	Sessions      SessionService
	Files         FileService
	Events        EventBroker
	Middlewares   MiddlewareSet
	StaticHandler http.Handler
}
