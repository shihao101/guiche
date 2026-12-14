package modelgateway

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

type OllamaAdapter struct{ ClientFactory ClientFactory }

func (a OllamaAdapter) ListModels(ctx context.Context, provider Provider, _ string) ([]ProviderModel, error) {
	client, base, err := providerHTTPClientWith(provider, a.ClientFactory)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []struct {
			Name  string "json:\"name\""
			Model string "json:\"model\""
		} "json:\"models\""
	}
	_, err = doJSON(ctx, client, http.MethodGet, endpoint(base, "api/tags"), "", nil, nil, &payload)
	if err != nil {
		return nil, err
	}
	models := make([]ProviderModel, 0, len(payload.Models))
	for _, item := range payload.Models {
		id := item.Name
		if id == "" {
			id = item.Model
		}
		if strings.TrimSpace(id) == "" {
			continue
		}
		models = append(models, ProviderModel{ID: id, DisplayName: id,
			Capabilities: map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true}})
	}
	return models, nil
}

func (a OllamaAdapter) Generate(ctx context.Context, provider Provider, _ string, model string, request GenerateRequest) (GenerateResponse, error) {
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
	body := map[string]any{"model": model, "messages": messages, "stream": false}
	options := map[string]any{}
	if request.Temperature != nil {
		options["temperature"] = *request.Temperature
	}
	if request.MaxOutputTokens > 0 {
		options["num_predict"] = request.MaxOutputTokens
	}
	if len(options) > 0 {
		body["options"] = options
	}
	var payload struct {
		Model   string "json:\"model\""
		Message struct {
			Content string "json:\"content\""
		} "json:\"message\""
		DoneReason      string "json:\"done_reason\""
		PromptEvalCount int64  "json:\"prompt_eval_count\""
		EvalCount       int64  "json:\"eval_count\""
	}
	started := time.Now()
	_, err = doJSON(ctx, client, http.MethodPost, endpoint(base, "api/chat"), "", nil, body, &payload)
	if err != nil {
		return GenerateResponse{}, err
	}
	if payload.Message.Content == "" {
		return GenerateResponse{}, errors.New("Ollama response did not contain text output")
	}
	usage := TokenUsage{InputTokens: payload.PromptEvalCount, OutputTokens: payload.EvalCount,
		TotalTokens:      payload.PromptEvalCount + payload.EvalCount,
		ProviderReported: payload.PromptEvalCount > 0 || payload.EvalCount > 0}
	if !usage.ProviderReported {
		usage.InputTokens = estimateInputTokens(request.Messages)
		usage.Estimated = true
	}
	providerModel := payload.Model
	if providerModel == "" {
		providerModel = model
	}
	return GenerateResponse{RequestID: request.RequestID, ProviderID: provider.ID, ModelID: request.Model.ModelID,
		ProviderModelID: providerModel, Content: payload.Message.Content, FinishReason: mergeFinishReason(payload.DoneReason),
		Usage: usage, Latency: time.Since(started)}, nil
}
