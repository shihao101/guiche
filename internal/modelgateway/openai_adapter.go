package modelgateway

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type OpenAICompatibleAdapter struct{ ClientFactory ClientFactory }

func (a OpenAICompatibleAdapter) ListModels(ctx context.Context, provider Provider, apiKey string) ([]ProviderModel, error) {
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Data []struct {
			ID string "json:\"id\""
		} "json:\"data\""
	}
	_, err = doJSON(ctx, client, http.MethodGet, endpoint(base, "models"), apiKey, nil, nil, &payload)
	if err != nil {
		return nil, err
	}
	models := make([]ProviderModel, 0, len(payload.Data))
	for _, item := range payload.Data {
		if strings.TrimSpace(item.ID) == "" {
			continue
		}
		models = append(models, ProviderModel{ID: item.ID, DisplayName: item.ID,
			Capabilities: map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true}})
	}
	return models, nil
}

func (a OpenAICompatibleAdapter) Generate(ctx context.Context, provider Provider, apiKey, model string, request GenerateRequest) (GenerateResponse, error) {
	if err := validateGenerateRequest(request); err != nil {
		return GenerateResponse{}, err
	}
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return GenerateResponse{}, err
	}
	messages := make([]map[string]string, 0, len(request.Messages))
	for _, item := range request.Messages {
		messages = append(messages, map[string]string{"role": item.Role, "content": item.Content})
	}
	body := map[string]any{"model": model, "messages": messages}
	if request.Temperature != nil {
		body["temperature"] = *request.Temperature
	}
	if request.MaxOutputTokens > 0 {
		body["max_tokens"] = request.MaxOutputTokens
	}
	var payload struct {
		ID      string "json:\"id\""
		Model   string "json:\"model\""
		Choices []struct {
			Message struct {
				Content string "json:\"content\""
			} "json:\"message\""
			FinishReason string "json:\"finish_reason\""
		} "json:\"choices\""
		Usage struct {
			PromptTokens     int64 "json:\"prompt_tokens\""
			CompletionTokens int64 "json:\"completion_tokens\""
			TotalTokens      int64 "json:\"total_tokens\""
		} "json:\"usage\""
	}
	started := time.Now()
	_, err = doJSON(ctx, client, http.MethodPost, endpoint(base, "chat/completions"), apiKey, nil, body, &payload)
	if err != nil {
		return GenerateResponse{}, err
	}
	if len(payload.Choices) == 0 {
		return GenerateResponse{}, errors.New("provider response did not contain a completion")
	}
	usage := TokenUsage{InputTokens: payload.Usage.PromptTokens, OutputTokens: payload.Usage.CompletionTokens,
		TotalTokens: payload.Usage.TotalTokens, ProviderReported: payload.Usage.TotalTokens > 0}
	if !usage.ProviderReported {
		usage.InputTokens = estimateInputTokens(request.Messages)
		usage.Estimated = true
	}
	providerModel := payload.Model
	if providerModel == "" {
		providerModel = model
	}
	return GenerateResponse{RequestID: request.RequestID, ProviderID: provider.ID, ModelID: request.Model.ModelID,
		ProviderModelID: providerModel, Content: payload.Choices[0].Message.Content,
		FinishReason: mergeFinishReason(payload.Choices[0].FinishReason), ProviderRequestID: payload.ID,
		Usage: usage, Latency: time.Since(started)}, nil
}
