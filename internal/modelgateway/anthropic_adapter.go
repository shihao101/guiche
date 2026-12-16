package modelgateway

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type AnthropicAdapter struct{ ClientFactory ClientFactory }

func (a AnthropicAdapter) ListModels(ctx context.Context, provider Provider, apiKey string) ([]ProviderModel, error) {
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID          string "json:\"id\""
			DisplayName string "json:\"display_name\""
		} "json:\"data\""
	}
	_, err = doJSON(ctx, client, http.MethodGet, endpoint(base, "v1/models"), "",
		map[string]string{"x-api-key": apiKey, "anthropic-version": "2023-06-01"}, nil, &payload)
	if err != nil {
		return nil, err
	}
	models := make([]ProviderModel, 0, len(payload.Data))
	for _, item := range payload.Data {
		if strings.TrimSpace(item.ID) == "" {
			continue
		}
		name := item.DisplayName
		if name == "" {
			name = item.ID
		}
		models = append(models, ProviderModel{ID: item.ID, DisplayName: name,
			Capabilities: map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true}})
	}
	return models, nil
}

func (a AnthropicAdapter) Generate(ctx context.Context, provider Provider, apiKey, model string, request GenerateRequest) (GenerateResponse, error) {
	if err := validateGenerateRequest(request); err != nil {
		return GenerateResponse{}, err
	}
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return GenerateResponse{}, err
	}
	system := make([]string, 0)
	messages := make([]map[string]string, 0, len(request.Messages))
	for _, item := range request.Messages {
		if item.Role == "system" {
			system = append(system, item.Content)
			continue
		}
		messages = append(messages, map[string]string{"role": item.Role, "content": item.Content})
	}
	if len(messages) == 0 {
		return GenerateResponse{}, errors.New("Anthropic requires a user or assistant message")
	}
	maxTokens := request.MaxOutputTokens
	if maxTokens <= 0 {
		return GenerateResponse{}, errors.New("Anthropic requires an explicit output-token budget or a configured model max_output_tokens capability")
	}
	body := map[string]any{"model": model, "messages": messages, "max_tokens": maxTokens}
	if len(system) > 0 {
		body["system"] = strings.Join(system, "\n\n")
	}
	if request.Temperature != nil {
		body["temperature"] = *request.Temperature
	}
	var payload struct {
		ID      string "json:\"id\""
		Model   string "json:\"model\""
		Content []struct {
			Type string "json:\"type\""
			Text string "json:\"text\""
		} "json:\"content\""
		StopReason string "json:\"stop_reason\""
		Usage      struct {
			InputTokens  int64 "json:\"input_tokens\""
			OutputTokens int64 "json:\"output_tokens\""
		} "json:\"usage\""
	}
	started := time.Now()
	_, err = doJSON(ctx, client, http.MethodPost, endpoint(base, "v1/messages"), "",
		map[string]string{"x-api-key": apiKey, "anthropic-version": "2023-06-01"}, body, &payload)
	if err != nil {
		return GenerateResponse{}, err
	}
	var content string
	for _, block := range payload.Content {
		if block.Type == "text" {
			content += block.Text
		}
	}
	if content == "" {
		return GenerateResponse{}, errors.New("Anthropic response did not contain text output")
	}
	usage := TokenUsage{InputTokens: payload.Usage.InputTokens, OutputTokens: payload.Usage.OutputTokens,
		TotalTokens:      payload.Usage.InputTokens + payload.Usage.OutputTokens,
		ProviderReported: payload.Usage.InputTokens > 0 || payload.Usage.OutputTokens > 0}
	if !usage.ProviderReported {
		usage.InputTokens = estimateInputTokens(request.Messages)
		usage.Estimated = true
	}
	providerModel := payload.Model
	if providerModel == "" {
		providerModel = model
	}
	return GenerateResponse{RequestID: request.RequestID, ProviderID: provider.ID, ModelID: request.Model.ModelID,
		ProviderModelID: providerModel, Content: content, FinishReason: mergeFinishReason(payload.StopReason),
		ProviderRequestID: payload.ID, Usage: usage, Latency: time.Since(started)}, nil
}
