package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/modelgateway"
)

const maxAPIProbeResponseBytes = 256 << 10

type APISafeEndpointProbeHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewAPISafeEndpointProbeHandler() *APISafeEndpointProbeHandler {
	return &APISafeEndpointProbeHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

func (h *APISafeEndpointProbeHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "API" || request.CapabilityKey != "api.safe_endpoint_probe" ||
		len(request.TargetRefs) != 1 || len(request.Parameters) != 0 {
		return nil, ErrInvalidRequest
	}
	target, err := apiEndpointURL(request.TargetRefs[0])
	if err != nil {
		return nil, err
	}
	factory := h.clientFactory
	if factory == nil {
		factory = func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		}
	}
	client, err := factory(target)
	if err != nil {
		return nil, fmt.Errorf("API endpoint rejected by outbound network policy: %w", err)
	}
	if client == nil {
		return nil, errors.New("API endpoint probe HTTP client is unavailable")
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	requestCtx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("could not build exact API endpoint GET request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("single API endpoint GET failed: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAPIProbeResponseBytes+1))
	if err != nil {
		return nil, errors.New("could not read bounded API endpoint response")
	}
	truncated := len(body) > maxAPIProbeResponseBytes
	if truncated {
		body = body[:maxAPIProbeResponseBytes]
	}
	hash := sha256.Sum256(body)
	topLevelKeys := make([]string, 0)
	var object map[string]json.RawMessage
	if json.Unmarshal(body, &object) == nil {
		for key := range object {
			topLevelKeys = append(topLevelKeys, safeExcerpt(key, 128))
		}
		sort.Strings(topLevelKeys)
	}
	headers := make(map[string]string)
	for _, key := range []string{
		"Content-Type", "Content-Length", "Cache-Control", "WWW-Authenticate",
		"Allow", "Server", "Strict-Transport-Security", "Content-Security-Policy",
		"X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy", "Permissions-Policy",
	} {
		if value := response.Header.Get(key); value != "" {
			headers[key] = safeExcerpt(value, 1024)
		}
	}
	finalURL := target
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL.String()
	}
	result := map[string]any{
		"status": "API_ENDPOINT_OBSERVED",
		"target_ref": request.TargetRefs[0],
		"request": map[string]any{
			"method": "GET", "redirects_followed": 0,
			"authentication_supplied": false, "query_parameters_supplied": false,
			"request_body_supplied": false, "caller_supplied_headers": false,
		},
		"response": map[string]any{
			"status_code": response.StatusCode,
			"final_url": finalURL,
			"content_type": safeExcerpt(response.Header.Get("Content-Type"), 256),
			"headers": headers,
			"body_sha256": hex.EncodeToString(hash[:]),
			"body_bytes": len(body),
			"body_truncated": truncated,
			"body_hash_scope": map[bool]string{true: "captured_prefix", false: "complete_response"}[truncated],
			"json_top_level_keys": topLevelKeys[:min(len(topLevelKeys), 100)],
		},
		"security_review": inspectWebResponse(response),
		"limitations": []string{
			"Exactly one HTTPS GET was sent to the exact API_ENDPOINT reference already included in the Task and active authorization scope.",
			"No credentials, cookies, query parameters, request body, custom method, redirects, route discovery or state-changing requests were used.",
			"Only response metadata, a bounded body hash and JSON top-level key names are retained; response values and raw body are not included.",
			"This observation does not establish authenticated authorization behavior or prove an exploitable vulnerability.",
			"Current shared outbound transport permits public-routable HTTPS hosts only; private, loopback and link-local targets are rejected and require a future scope-aware isolated executor.",
		},
	}
	return json.Marshal(result)
}

func apiEndpointURL(reference string) (string, error) {
	kind, value, ok := strings.Cut(strings.TrimSpace(reference), ":")
	if !ok || !strings.EqualFold(kind, "API_ENDPOINT") || value == "" {
		return "", errors.New("API probe requires one typed API_ENDPOINT reference")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		parsed.Opaque != "" || strings.ContainsAny(parsed.Path, "\r\n") {
		return "", errors.New("API endpoint must be an exact HTTPS URL without credentials, query parameters or fragments")
	}
	return parsed.String(), nil
}
