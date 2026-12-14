package modelgateway

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type GeminiAdapter struct{ ClientFactory ClientFactory }

func (a GeminiAdapter) ListModels(ctx context.Context, provider Provider, apiKey string) ([]ProviderModel, error) {
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []struct {
			Name             string   "json:\"name\""
			DisplayName      string   "json:\"displayName\""
			InputTokenLimit  int      "json:\"inputTokenLimit\""
			OutputTokenLimit int      "json:\"outputTokenLimit\""
			SupportedMethods []string "json:\"supportedGenerationMethods\""
		} "json:\"models\""
	}
	_, err = doJSON(ctx, client, http.MethodGet, endpoint(base, "v1beta/models"), "",
		map[string]string{"x-goog-api-key": apiKey}, nil, &payload)
	if err != nil {
		return nil, err
	}
	models := make([]ProviderModel, 0, len(payload.Models))
	for _, item := range payload.Models {
		id := strings.TrimPrefix(item.Name, "models/")
		if strings.TrimSpace(id) == "" {
			continue
		}
		capabilities := map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true}
		models = append(models, ProviderModel{ID: id, DisplayName: item.DisplayName,
			Capabilities: capabilities, ContextWindow: item.InputTokenLimit, MaxOutputTokens: item.OutputTokenLimit})
	}
	return models, nil
}

func (a GeminiAdapter) Generate(ctx context.Context, provider Provider, apiKey, model string, request GenerateRequest) (GenerateResponse, error) {
	if err := validateGenerateRequest(request); err != nil {
		return GenerateResponse{}, err
	}
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return GenerateResponse{}, err
	}
	contents := make([]map[string]any, 0, len(request.Messages))
	systemParts := make([]map[string]string, 0)
	for _, item := range request.Messages {
		if item.Role == "system" {
			systemParts = append(systemParts, map[string]string{"text": item.Content})
			continue
		}
		role := "user"
		if item.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]any{"role": role, "parts": []map[string]string{{"text": item.Content}}})
	}
	if len(contents) == 0 {
		return GenerateResponse{}, errors.New("Gemini requires at least one user or assistant message")
	}
	body := map[string]any{"contents": contents}
	if len(systemParts) > 0 {
		body["systemInstruction"] = map[string]any{"parts": systemParts}
	}
	generation := map[string]any{}
	if request.Temperature != nil {
		generation["temperature"] = *request.Temperature
	}
	if request.MaxOutputTokens > 0 {
		generation["maxOutputTokens"] = request.MaxOutputTokens
	}
	if len(generation) > 0 {
		body["generationConfig"] = generation
	}
	var payload struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string "json:\"text\""
				} "json:\"parts\""
			} "json:\"content\""
			FinishReason string "json:\"finishReason\""
		} "json:\"candidates\""
		Usage struct {
			PromptTokens int64 "json:\"promptTokenCount\""
			OutputTokens int64 "json:\"candidatesTokenCount\""
			TotalTokens  int64 "json:\"totalTokenCount\""
		} "json:\"usageMetadata\""
	}
	started := time.Now()
	_, err = doJSON(ctx, client, http.MethodPost, endpoint(base, "v1beta/models/"+quoteModel(model)+":generateContent"), "",
		map[string]string{"x-goog-api-key": apiKey}, body, &payload)
	if err != nil {
		return GenerateResponse{}, err
	}
	if len(payload.Candidates) == 0 {
		return GenerateResponse{}, errors.New("Gemini response did not contain a candidate")
	}
	var content string
	for _, part := range payload.Candidates[0].Content.Parts {
		content += part.Text
	}
	if content == "" {
		return GenerateResponse{}, errors.New("Gemini response did not contain text output")
	}
	usage := TokenUsage{InputTokens: payload.Usage.PromptTokens, OutputTokens: payload.Usage.OutputTokens,
		TotalTokens: payload.Usage.TotalTokens, ProviderReported: payload.Usage.TotalTokens > 0}
	if !usage.ProviderReported {
		usage.InputTokens = estimateInputTokens(request.Messages)
		usage.Estimated = true
	}
	return GenerateResponse{RequestID: request.RequestID, ProviderID: provider.ID, ModelID: request.Model.ModelID,
		ProviderModelID: model, Content: content, FinishReason: mergeFinishReason(payload.Candidates[0].FinishReason),
		Usage: usage, Latency: time.Since(started)}, nil
}
