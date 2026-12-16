package modelgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"time"
)

type ClientFactory func(Provider) (*http.Client, *url.URL, error)

func providerHTTPClient(provider Provider) (*http.Client, *url.URL, error) {
	return providerHTTPClientWith(provider, nil)
}

func providerHTTPClientWith(provider Provider, factory ClientFactory) (*http.Client, *url.URL, error) {
	base, err := ValidateBaseURL(provider.Protocol, provider.BaseURL)
	if err != nil {
		return nil, nil, err
	}
	if factory != nil {
		return factory(provider)
	}
	client, err := NewProviderHTTPClient(provider.Protocol, provider.BaseURL)
	if err != nil {
		return nil, nil, err
	}
	return client, base, nil
}

func doJSON(ctx context.Context, client *http.Client, method, target, apiKey string,
	headers map[string]string, requestBody any, destination any) (http.Header, error) {
	var body io.Reader
	if requestBody != nil {
		encoded, err := json.Marshal(requestBody)
		if err != nil {
			return nil, fmt.Errorf("encode provider request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, errors.New("build provider request failed")
	}
	req.Header.Set("Accept", "application/json")
	if requestBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	started := time.Now()
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("provider network request failed after %s: %w", time.Since(started).Round(time.Millisecond), err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return response.Header, errors.New("read provider response failed")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return response.Header, &ProviderHTTPError{
			StatusCode: response.StatusCode,
			Category: classifyProviderStatus(response.StatusCode),
			Summary: providerErrorSummary(raw),
		}
	}
	if destination != nil {
		if err := json.Unmarshal(raw, destination); err != nil {
			return response.Header, errors.New("provider returned invalid JSON")
		}
	}
	_ = started
	return response.Header, nil
}

type ProviderHTTPError struct {
	StatusCode int
	Category   string
	Summary    string
}

func (e *ProviderHTTPError) Error() string {
	message := fmt.Sprintf("provider request failed: %s (HTTP %d)", e.Category, e.StatusCode)
	if e.Summary != "" {
		return message + ": " + e.Summary
	}
	return message
}

var (
	providerBearerSecretPattern = regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9._~+/=-]+`)
	providerInlineSecretPattern = regexp.MustCompile(`(?i)["']?(api[_-]?key|access[_-]?token|token|secret|password)["']?\s*[:=]\s*("[^"]*"|'[^']*'|[^,\s}]+)`)
)

func providerErrorSummary(raw []byte) string {
	var payload map[string]any
	summary := ""
	if json.Unmarshal(raw, &payload) == nil {
		for _, key := range []string{"error", "message", "detail"} {
			if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
				summary = value
				break
			}
		}
	}
	if summary == "" {
		summary = string(raw)
	}
	summary = providerBearerSecretPattern.ReplaceAllString(summary, "Bearer [REDACTED]")
	summary = providerInlineSecretPattern.ReplaceAllString(summary, "$1=[REDACTED]")
	summary = strings.Map(func(value rune) rune {
		if unicode.IsControl(value) && value != '\t' {
			return ' '
		}
		return value
	}, summary)
	summary = strings.TrimSpace(summary)
	if runes := []rune(summary); len(runes) > 512 {
		summary = string(runes[:512]) + "…"
	}
	return summary
}

func classifyProviderStatus(status int) string {
	switch status {
	case http.StatusUnauthorized:
		return "AUTHENTICATION_FAILED"
	case http.StatusForbidden:
		return "AUTHORIZATION_FAILED"
	case http.StatusTooManyRequests:
		return "RATE_LIMITED"
	case http.StatusNotFound:
		return "MODEL_OR_ENDPOINT_NOT_FOUND"
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return "PROVIDER_TIMEOUT"
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "REQUEST_INVALID"
	default:
		if status >= 500 {
			return "PROVIDER_UNAVAILABLE"
		}
		return "PROVIDER_REJECTED"
	}
}

func validateGenerateRequest(request GenerateRequest) error {
	if request.RequestID == "" || request.ProjectID == "" || request.TaskProfile == "" ||
		request.Model.ProviderID == "" || request.Model.ModelID == "" || len(request.Messages) == 0 {
		return errors.New("model request must include request, project, task profile, model and messages")
	}
	if request.MaxOutputTokens < 0 {
		return errors.New("max output token limit must not be negative")
	}
	if request.Temperature != nil && (*request.Temperature < 0 || *request.Temperature > 2) {
		return errors.New("temperature must be between 0 and 2")
	}
	for _, message := range request.Messages {
		if message.Role != "system" && message.Role != "user" && message.Role != "assistant" {
			return fmt.Errorf("unsupported message role %q", message.Role)
		}
		if strings.TrimSpace(message.Content) == "" {
			return errors.New("model message content must not be empty")
		}
	}
	return nil
}

func mergeFinishReason(value string) string {
	switch strings.ToLower(value) {
	case "stop", "end_turn", "stop_sequence", "completed", "done":
		return "STOP"
	case "length", "max_tokens", "max_output_tokens":
		return "MAX_TOKENS"
	case "tool_calls", "tool_use", "function_call":
		return "TOOL_CALLS"
	case "safety", "content_filter", "blocked":
		return "CONTENT_FILTERED"
	default:
		return "UNKNOWN"
	}
}

func estimateInputTokens(messages []Message) int64 {
	characters := 0
	for _, message := range messages {
		characters += len([]rune(message.Role)) + len([]rune(message.Content))
	}
	return int64((characters + 2) / 3)
}

func quoteModel(model string) string { return url.PathEscape(model) }
