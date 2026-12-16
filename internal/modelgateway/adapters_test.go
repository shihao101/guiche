package modelgateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func fakeFactory(handler roundTripFunc) ClientFactory {
	return func(provider Provider) (*http.Client, *url.URL, error) {
		parsed, err := ValidateBaseURL(provider.Protocol, provider.BaseURL)
		if err != nil {
			return nil, nil, err
		}
		return &http.Client{Transport: handler, Timeout: time.Second}, parsed, nil
	}
}

func providerResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func testRequest(providerID, modelID string) GenerateRequest {
	return GenerateRequest{
		RequestID: "request-test-001", ProjectID: "10000000-0000-4000-8000-000000000001",
		TaskProfile:     "GENERAL_ASSISTANT",
		Model:           ModelReference{ProviderID: providerID, ModelID: modelID},
		Messages:        []Message{{Role: "system", Content: "system rule"}, {Role: "user", Content: "hello"}},
		MaxOutputTokens: 128,
	}
}

func TestOpenAICompatibleAdapterMapsChatAndUsage(t *testing.T) {
	provider := Provider{ID: "p-openai", Protocol: ProtocolOpenAICompatible, BaseURL: "https://api.example.com/v1"}
	adapter := OpenAICompatibleAdapter{ClientFactory: fakeFactory(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != "/v1/chat/completions" {
			t.Fatalf("unexpected request: %s %s", req.Method, req.URL.Path)
		}
		if req.Header.Get("Authorization") != "Bearer top-secret" {
			t.Fatal("Bearer credential header missing")
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["model"] != "gpt-test" {
			t.Fatalf("model payload = %#v", payload["model"])
		}
		return providerResponse(http.StatusOK, `{"id":"resp-1","model":"gpt-test","choices":[{"message":{"content":"hello from model"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`), nil
	})}
	response, err := adapter.Generate(context.Background(), provider, "top-secret", "gpt-test", testRequest(provider.ID, "model-1"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "hello from model" || response.FinishReason != "STOP" || response.Usage.TotalTokens != 15 || !response.Usage.ProviderReported {
		t.Fatalf("unexpected normalized response: %+v", response)
	}
}

func TestAnthropicAdapterMapsSystemAndMessageBlocks(t *testing.T) {
	provider := Provider{ID: "p-anthropic", Protocol: ProtocolAnthropic, BaseURL: "https://api.anthropic.com"}
	adapter := AnthropicAdapter{ClientFactory: fakeFactory(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/messages" || req.Header.Get("x-api-key") != "anthropic-secret" || req.Header.Get("anthropic-version") != "2023-06-01" {
			t.Fatalf("Anthropic request headers/path incorrect: %s %#v", req.URL.Path, req.Header)
		}
		var payload struct {
			System   string              `json:"system"`
			Messages []map[string]string `json:"messages"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.System != "system rule" || len(payload.Messages) != 1 || payload.Messages[0]["role"] != "user" {
			t.Fatalf("Anthropic message mapping incorrect: %+v", payload)
		}
		return providerResponse(http.StatusOK, `{"id":"msg-1","model":"claude-test","content":[{"type":"text","text":"hello anthropic"}],"stop_reason":"end_turn","usage":{"input_tokens":7,"output_tokens":4}}`), nil
	})}
	response, err := adapter.Generate(context.Background(), provider, "anthropic-secret", "claude-test", testRequest(provider.ID, "model-2"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "hello anthropic" || response.Usage.TotalTokens != 11 || response.FinishReason != "STOP" {
		t.Fatalf("unexpected Anthropic response: %+v", response)
	}
}


func TestAnthropicAdapterDoesNotInventOutputTokenBudget(t *testing.T) {
	provider := Provider{ID: "p-anthropic", Protocol: ProtocolAnthropic, BaseURL: "https://api.anthropic.com"}
	adapter := AnthropicAdapter{ClientFactory: fakeFactory(func(req *http.Request) (*http.Response, error) {
		t.Fatal("Anthropic request must not be sent without a configured output-token ceiling")
		return nil, nil
	})}
	request := testRequest(provider.ID, "model-2")
	request.MaxOutputTokens = 0
	if _, err := adapter.Generate(context.Background(), provider, "anthropic-secret", "claude-test", request); err == nil {
		t.Fatal("Anthropic adapter silently applied an implicit output-token budget")
	}
}

func TestGeminiAdapterMapsGenerateContentAndMetadata(t *testing.T) {
	provider := Provider{ID: "p-gemini", Protocol: ProtocolGemini, BaseURL: "https://generativelanguage.googleapis.com"}
	adapter := GeminiAdapter{ClientFactory: fakeFactory(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1beta/models/gemini-test:generateContent" || req.Header.Get("x-goog-api-key") != "gemini-secret" {
			t.Fatalf("Gemini request path/header incorrect: %s %#v", req.URL.Path, req.Header)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		return providerResponse(http.StatusOK, `{"candidates":[{"content":{"parts":[{"text":"hello gemini"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":8,"candidatesTokenCount":3,"totalTokenCount":11}}`), nil
	})}
	response, err := adapter.Generate(context.Background(), provider, "gemini-secret", "gemini-test", testRequest(provider.ID, "model-3"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "hello gemini" || response.Usage.TotalTokens != 11 || response.ProviderModelID != "gemini-test" {
		t.Fatalf("unexpected Gemini response: %+v", response)
	}
}

func TestOllamaAdapterMapsNativeChat(t *testing.T) {
	provider := Provider{ID: "p-ollama", Protocol: ProtocolOllama, BaseURL: "http://127.0.0.1:11434"}
	adapter := OllamaAdapter{ClientFactory: fakeFactory(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/api/chat" {
			t.Fatalf("Ollama path = %s", req.URL.Path)
		}
		var payload struct {
			Stream bool   `json:"stream"`
			Model  string `json:"model"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Stream || payload.Model != "qwen-test" {
			t.Fatalf("Ollama request = %+v", payload)
		}
		return providerResponse(http.StatusOK, `{"model":"qwen-test","message":{"content":"hello local"},"done":true,"done_reason":"stop","prompt_eval_count":6,"eval_count":4}`), nil
	})}
	response, err := adapter.Generate(context.Background(), provider, "", "qwen-test", testRequest(provider.ID, "model-4"))
	if err != nil {
		t.Fatal(err)
	}
	if response.Content != "hello local" || response.Usage.TotalTokens != 10 || !response.Usage.ProviderReported {
		t.Fatalf("unexpected Ollama response: %+v", response)
	}
}

func TestGenerateRequestRejectsUnsupportedRolesAndInvalidBudgets(t *testing.T) {
	request := testRequest("provider", "model")
	request.Messages[0].Role = "tool"
	if err := validateGenerateRequest(request); err == nil {
		t.Fatal("unsupported role must be rejected")
	}
	request = testRequest("provider", "model")
	request.MaxOutputTokens = 200000
	if err := validateGenerateRequest(request); err != nil {
		t.Fatalf("large operator-selected output token budget should be accepted: %v", err)
	}
	request.MaxOutputTokens = -1
	if err := validateGenerateRequest(request); err == nil {
		t.Fatal("negative output token budget must be rejected")
	}
}
