package modelgateway

import "errors"

type AdapterRegistry struct {
	adapters map[Protocol]Adapter
}

func NewAdapterRegistry() *AdapterRegistry {
	return &AdapterRegistry{adapters: map[Protocol]Adapter{
		ProtocolOpenAICompatible: OpenAICompatibleAdapter{},
		ProtocolAnthropic:        AnthropicAdapter{},
		ProtocolGemini:           GeminiAdapter{},
		ProtocolOllama:           OllamaAdapter{},
	}}
}

func (r *AdapterRegistry) Get(protocol Protocol) (Adapter, error) {
	if r == nil {
		return nil, errors.New("model adapter registry is not initialized")
	}
	adapter, ok := r.adapters[protocol]
	if !ok {
		return nil, errors.New("no adapter registered for provider protocol")
	}
	return adapter, nil
}
