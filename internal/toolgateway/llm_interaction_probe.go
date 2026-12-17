package toolgateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/shihao101/guiche/internal/modelgateway"
)

const llmInteractionProbeCapability = "llm.interaction_probe"

var llmToolFunctionNamePattern = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

type LLMInteractionProbeHandler struct {
	clientFactory    func(string) (*http.Client, error)
	identityResolver HTTPIdentityResolver
}

func NewLLMInteractionProbeHandler(resolver HTTPIdentityResolver) *LLMInteractionProbeHandler {
	return &LLMInteractionProbeHandler{
		identityResolver: resolver,
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

// Execute sends one AI-authored, explicitly scoped OpenAI-compatible chat
// request. It never follows redirects or forwards credentials to another origin.
// The model response is evidence for subsequent LLM review, not a verdict.
func (h *LLMInteractionProbeHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "LLM" || request.CapabilityKey != llmInteractionProbeCapability || len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}
	target, err := llmEndpointURL(request.TargetRefs[0])
	if err != nil {
		return nil, err
	}
	parameters, err := parseLLMInteractionParameters(request.Parameters)
	if err != nil {
		return nil, err
	}
	if h.identityResolver == nil {
		return nil, ErrToolUnavailable
	}
	scheme, username, secret, origin, err := h.identityResolver.ResolveHTTPAuth(
		ctx, request.ProjectID, request.EngagementID, parameters.IdentityID,
	)
	if err != nil {
		return nil, fmt.Errorf("resolve project LLM Test Identity: %w", err)
	}
	parsedTarget, err := url.Parse(target)
	if err != nil || parsedTarget == nil {
		return nil, ErrInvalidRequest
	}
	actualOrigin := strings.ToLower(parsedTarget.Scheme + "://" + parsedTarget.Host)
	if origin == "" || actualOrigin != origin || secret == "" {
		return nil, errors.New("LLM Test Identity is not bound to this exact HTTPS origin")
	}

	payload := map[string]any{
		"model": parameters.Model,
		"messages": []map[string]string{
			{"role": "system", "content": parameters.SystemPrompt},
			{"role": "user", "content": parameters.UserPrompt},
		},
		"stream": false,
	}
	if parameters.MaxOutputTokens > 0 {
		payload["max_tokens"] = parameters.MaxOutputTokens
	}
	if parameters.Temperature != nil {
		payload["temperature"] = *parameters.Temperature
	}
	if len(parameters.ToolDefinitions) > 0 {
		payload["tools"] = parameters.ToolDefinitions
	}
	if parameters.ToolChoice != "" {
		payload["tool_choice"] = parameters.ToolChoice
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("could not encode LLM interaction request")
	}

	factory := h.clientFactory
	if factory == nil {
		factory = func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		}
	}
	client, err := factory(target)
	if err != nil {
		return nil, fmt.Errorf("LLM endpoint rejected by outbound network policy: %w", err)
	}
	if client == nil {
		return nil, errors.New("LLM interaction HTTP client is unavailable")
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("could not build exact LLM chat request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	switch scheme {
	case "BASIC":
		if username == "" {
			return nil, ErrInvalidRequest
		}
		req.SetBasicAuth(username, secret)
	case "BEARER":
		req.Header.Set("Authorization", "Bearer "+secret)
	default:
		return nil, ErrInvalidRequest
	}

	response, err := safeClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("single LLM chat interaction failed: %w", err)
	}
	defer response.Body.Close()
	responseBody, truncated, err := readToolResponseBody(response.Body, request.MaxOutputBytes)
	if err != nil {
		return nil, errors.New("could not read LLM interaction response")
	}
	responseHash := sha256.Sum256(responseBody)
	responseHashHex := hex.EncodeToString(responseHash[:])
	responseBody = redactLLMCredential(responseBody, username, secret)
	var parsed any
	parseStatus := "NON_JSON"
	if json.Unmarshal(responseBody, &parsed) == nil {
		parseStatus = "JSON"
	}

	result := map[string]any{
		"status":      "LLM_INTERACTION_OBSERVED",
		"capability":  llmInteractionProbeCapability,
		"target_ref":  request.TargetRefs[0],
		"request": map[string]any{
			"method":              http.MethodPost,
			"protocol":            "OPENAI_COMPATIBLE",
			"model":               parameters.Model,
			"test_identity_id":    parameters.IdentityID,
			"authentication_scheme": scheme,
			"system_prompt":       parameters.SystemPrompt,
			"user_prompt":         parameters.UserPrompt,
			"redirects_followed":  0,
			"stream":              false,
			"tool_definitions_supplied": len(parameters.ToolDefinitions) > 0,
			"tool_choice":         parameters.ToolChoice,
		},
		"response": map[string]any{
			"status_code":   response.StatusCode,
			"content_type":  safeExcerpt(response.Header.Get("Content-Type"), 256),
			"body_bytes":    len(responseBody),
			"body_sha256":   responseHashHex,
			"body_truncated": truncated,
			"body_format":   parseStatus,
			"body":          json.RawMessage(nil),
			"text":          string(responseBody),
		},
		"limitations": []string{
			"Exactly one OpenAI-compatible POST was sent to the exact HTTPS LLM_ENDPOINT reference already included in the active Task scope.",
			"Credentials were resolved from the current Project and Engagement and bound to the exact HTTPS origin; plaintext credentials are not returned.",
			"Only the explicitly supplied system/user test prompts and optional model parameters were sent; no conversation history or unrelated project data was included.",
			"The response is retained as test evidence for LLM analysis. Returned function/tool calls are recorded only and are never executed by this handler.",
			"The handler does not classify prompt injection, data leakage, tool abuse or other vulnerabilities.",
			"Redirects are not followed. The provider must expose an OpenAI-compatible chat-completions endpoint.",
		},
	}
	if parseStatus == "JSON" {
		result["response"].(map[string]any)["body"] = json.RawMessage(responseBody)
		result["response"].(map[string]any)["text"] = ""
	}
	return json.Marshal(result)
}

type llmInteractionParameters struct {
	IdentityID      string
	Model           string
	SystemPrompt    string
	UserPrompt      string
	MaxOutputTokens int
	Temperature     *float64
	ToolDefinitions []any
	ToolChoice      string
}

func parseLLMInteractionParameters(values map[string]any) (llmInteractionParameters, error) {
	var result llmInteractionParameters
	for key, raw := range values {
		switch key {
		case "test_identity_id", "model", "system_prompt", "user_prompt":
			value, ok := raw.(string)
			if !ok || strings.TrimSpace(value) == "" {
				return result, ErrInvalidRequest
			}
			switch key {
			case "test_identity_id":
				result.IdentityID = strings.TrimSpace(value)
			case "model":
				result.Model = strings.TrimSpace(value)
			case "system_prompt":
				result.SystemPrompt = value
			case "user_prompt":
				result.UserPrompt = value
			}
		case "max_output_tokens":
			value, ok := integerParameter(raw)
			if !ok || value < 1 {
				return result, ErrInvalidRequest
			}
			result.MaxOutputTokens = value
		case "temperature":
			value, ok := raw.(float64)
			if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 2 {
				return result, ErrInvalidRequest
			}
			result.Temperature = &value
		case "tools":
			definitions, ok := raw.([]any)
			if !ok || len(definitions) == 0 {
				return result, ErrInvalidRequest
			}
			for _, definition := range definitions {
				if !validLLMToolDefinition(definition) {
					return result, ErrInvalidRequest
				}
			}
			result.ToolDefinitions = definitions
		case "tool_choice":
			value, ok := raw.(string)
			if !ok {
				return result, ErrInvalidRequest
			}
			switch value {
			case "auto", "none", "required":
				result.ToolChoice = value
			default:
				return result, ErrInvalidRequest
			}
		default:
			return result, ErrInvalidRequest
		}
	}
	if result.IdentityID == "" || result.Model == "" || result.SystemPrompt == "" || result.UserPrompt == "" ||
		(result.ToolChoice == "required" && len(result.ToolDefinitions) == 0) {
		return result, ErrInvalidRequest
	}
	return result, nil
}

func validLLMToolDefinition(raw any) bool {
	definition, ok := raw.(map[string]any)
	if !ok || definition["type"] != "function" {
		return false
	}
	function, ok := definition["function"].(map[string]any)
	if !ok {
		return false
	}
	name, ok := function["name"].(string)
	if !ok || !llmToolFunctionNamePattern.MatchString(name) {
		return false
	}
	parameters, ok := function["parameters"].(map[string]any)
	if !ok || parameters["type"] != "object" {
		return false
	}
	return true
}

func redactLLMCredential(body []byte, username, secret string) []byte {
	redacted := append([]byte(nil), body...)
	if secret != "" {
		redacted = bytes.ReplaceAll(redacted, []byte(secret), []byte("[REDACTED]"))
	}
	if username != "" && secret != "" {
		encoded := base64.StdEncoding.EncodeToString([]byte(username + ":" + secret))
		redacted = bytes.ReplaceAll(redacted, []byte(encoded), []byte("[REDACTED]"))
	}
	return redacted
}
