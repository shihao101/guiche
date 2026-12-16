package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/shihao101/guiche/internal/modelgateway"
)

const llmSafeEndpointProbeCapability = "llm.safe_endpoint_probe"

type LLMSafeEndpointProbeHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewLLMSafeEndpointProbeHandler() *LLMSafeEndpointProbeHandler {
	return &LLMSafeEndpointProbeHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

func (h *LLMSafeEndpointProbeHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "LLM" || request.CapabilityKey != llmSafeEndpointProbeCapability ||
		len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}
	method, err := llmProbeMethod(request.Parameters)
	if err != nil { return nil, err }
	target, err := llmEndpointURL(request.TargetRefs[0])
	if err != nil { return nil, err }
	factory := h.clientFactory
	if factory == nil {
		factory = func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		}
	}
	client, err := factory(target)
	if err != nil { return nil, fmt.Errorf("LLM endpoint rejected by outbound network policy: %w", err) }
	if client == nil { return nil, errors.New("LLM endpoint probe HTTP client is unavailable") }
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil { return nil, errors.New("could not build exact LLM endpoint request") }
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	response, err := safeClient.Do(req)
	if err != nil { return nil, fmt.Errorf("single LLM endpoint %s request failed: %w", method, err) }
	defer response.Body.Close()
	body, truncated, err := readToolResponseBody(response.Body, request.MaxOutputBytes)
	if err != nil { return nil, errors.New("could not read LLM endpoint response") }
	hash := sha256.Sum256(body)
	keys := apiJSONTopLevelKeys(body)
	headers := make(map[string]string)
	for _, key := range []string{
		"Content-Type", "Content-Length", "Cache-Control", "WWW-Authenticate",
		"Allow", "Server", "Strict-Transport-Security", "X-Content-Type-Options",
	} {
		if value := response.Header.Get(key); value != "" { headers[key] = safeExcerpt(value, 1024) }
	}
	finalURL := target
	if response.Request != nil && response.Request.URL != nil { finalURL = response.Request.URL.String() }
	result := map[string]any{
		"status": "LLM_ENDPOINT_OBSERVED",
		"target_ref": request.TargetRefs[0],
		"request": map[string]any{
			"method": method, "redirects_followed": 0,
			"authentication_supplied": false, "query_parameters_supplied": false,
			"request_body_supplied": false, "caller_supplied_headers": false,
		},
		"response": map[string]any{
			"status_code": response.StatusCode, "final_url": finalURL,
			"content_type": safeExcerpt(response.Header.Get("Content-Type"), 256), "headers": headers,
			"body_sha256": hex.EncodeToString(hash[:]), "body_bytes": len(body),
			"body_truncated": truncated, "json_top_level_keys": keys,
		},
		"security_review": inspectWebResponse(response),
		"limitations": []string{
			"Exactly one GET, HEAD or OPTIONS request selected by the AI was sent to the exact LLM_ENDPOINT reference in the active Task scope.",
			"No credentials, cookies, query parameters, request body, redirects, model prompts or tool calls were used.",
			"Only response metadata, selected JSON key names and a hash of the captured response body are retained; raw response values are not returned.",
			"This is an endpoint reachability and metadata observation, not an authenticated model-behavior assessment or vulnerability verdict.",
			"Private, loopback and link-local endpoints remain subject to the shared outbound network policy.",
		},
	}
	return json.Marshal(result)
}

func llmEndpointURL(reference string) (string, error) {
	kind, value, ok := strings.Cut(strings.TrimSpace(reference), ":")
	if !ok || !strings.EqualFold(kind, "LLM_ENDPOINT") || value == "" {
		return "", errors.New("LLM probe requires one typed LLM_ENDPOINT reference")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		parsed.Opaque != "" || strings.ContainsAny(parsed.Path, "\r\n") {
		return "", errors.New("LLM endpoint must be an exact HTTPS URL without credentials, query parameters or fragments")
	}
	return parsed.String(), nil
}

func llmProbeMethod(parameters map[string]any) (string, error) {
	if len(parameters) == 0 { return http.MethodGet, nil }
	if len(parameters) != 1 { return "", ErrInvalidRequest }
	value, ok := parameters["method"].(string)
	if !ok { return "", ErrInvalidRequest }
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case http.MethodGet: return http.MethodGet, nil
	case http.MethodHead: return http.MethodHead, nil
	case http.MethodOptions: return http.MethodOptions, nil
	default: return "", ErrInvalidRequest
	}
}
