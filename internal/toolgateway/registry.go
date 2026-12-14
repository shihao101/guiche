package toolgateway

import (
	"errors"
	"sync"
)

type Registry struct {
	mu       sync.RWMutex
	handlers map[string]Handler
}

func NewRegistry() *Registry {
	return &Registry{handlers: make(map[string]Handler)}
}

func (r *Registry) Register(toolKey string, handler Handler) error {
	if r == nil || toolKey == "" || handler == nil {
		return errors.New("tool key and handler are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.handlers[toolKey]; exists {
		return errors.New("tool key is already registered")
	}
	r.handlers[toolKey] = handler
	return nil
}

func (r *Registry) Get(toolKey string) (Handler, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	handler, ok := r.handlers[toolKey]
	return handler, ok
}
