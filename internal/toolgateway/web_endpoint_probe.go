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
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/modelgateway"
)

type WebSafeEndpointProbeHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewWebSafeEndpointProbeHandler() *WebSafeEndpointProbeHandler {
	return &WebSafeEndpointProbeHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

func (h *WebSafeEndpointProbeHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "WEB" || request.CapabilityKey != "web.safe_endpoint_probe" || len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}
	method, err := apiProbeMethod(request.Parameters)
	if err != nil { return nil, err }
	target, err := webEndpointURL(request.TargetRefs[0])
	if err != nil { return nil, err }
	factory := h.clientFactory
	if factory == nil {
		factory = func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		}
	}
	client, err := factory(target)
	if err != nil { return nil, fmt.Errorf("Web endpoint rejected by outbound network policy: %w", err) }
	if client == nil { return nil, errors.New("Web endpoint probe HTTP client is unavailable") }
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	requestCtx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, method, target, nil)
	if err != nil { return nil, errors.New("could not build exact Web endpoint request") }
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.1")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	response, err := safeClient.Do(req)
	if err != nil { return nil, fmt.Errorf("single Web endpoint request failed: %w", err) }
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxAPIProbeResponseBytes+1))
	if err != nil { return nil, errors.New("could not read bounded Web endpoint response") }
	truncated := len(body) > maxAPIProbeResponseBytes
	if truncated { body = body[:maxAPIProbeResponseBytes] }
	hash := sha256.Sum256(body)
	jsonShape := apiJSONShape(body)
	jsonShapeStatus := "UNAVAILABLE_NON_JSON"
	if truncated { jsonShapeStatus = "UNAVAILABLE_TRUNCATED" } else if jsonShape != nil { jsonShapeStatus = "COMPLETE" }
	headers := make(map[string]string)
	for _, key := range []string{
		"Content-Type", "Content-Length", "Cache-Control", "Allow", "Server",
		"Strict-Transport-Security", "Content-Security-Policy", "X-Content-Type-Options",
		"X-Frame-Options", "Referrer-Policy", "Permissions-Policy",
		"Access-Control-Allow-Origin", "Access-Control-Allow-Methods",
		"Access-Control-Allow-Headers", "Access-Control-Allow-Credentials",
		"Access-Control-Max-Age", "WWW-Authenticate",
	} {
		if value := response.Header.Get(key); value != "" { headers[key] = safeExcerpt(value, 1024) }
	}
	finalURL := target
	if response.Request != nil && response.Request.URL != nil { finalURL = response.Request.URL.String() }
	result := map[string]any{
		"status": "WEB_ENDPOINT_OBSERVED",
		"target_ref": request.TargetRefs[0],
		"request": map[string]any{
			"method": method, "redirects_followed": 0,
			"authentication_supplied": false, "cookies_supplied": false,
			"query_parameters_supplied": false, "request_body_supplied": false,
			"caller_supplied_headers": false,
		},
		"response": map[string]any{
			"status_code": response.StatusCode, "final_url": finalURL,
			"content_type": safeExcerpt(response.Header.Get("Content-Type"), 256),
			"headers": headers, "body_sha256": hex.EncodeToString(hash[:]),
			"body_bytes": len(body), "body_truncated": truncated,
			"body_hash_scope": map[bool]string{true:"captured_prefix",false:"complete_response"}[truncated],
			"json_top_level_keys": apiJSONTopLevelKeys(body),
			"json_shape_status": jsonShapeStatus, "json_shape": jsonShape,
		},
		"web_security_review": inspectWebResponse(response),
		"limitations": []string{
			"Exactly one HTTPS GET, HEAD or OPTIONS request selected by the AI was sent to the exact WEB_ENDPOINT reference already included in the Task and active authorization scope.",
			"No credentials, cookies, query parameters, request body, custom method, redirects, crawling, route discovery or state-changing requests were used.",
			"Only response metadata, selected security headers, a bounded body hash, JSON key names and bounded JSON value-type structure are retained; raw response values are not returned.",
			"This single endpoint observation is not a vulnerability verdict and does not establish authenticated behavior or coverage of other routes.",
			"Current shared outbound transport permits public-routable HTTPS hosts only; private, loopback and link-local targets require a future scope-aware isolated executor.",
		},
	}
	return json.Marshal(result)
}

func webEndpointURL(reference string) (string, error) {
	kind, value, ok := strings.Cut(strings.TrimSpace(reference), ":")
	if !ok || !strings.EqualFold(kind, "WEB_ENDPOINT") || value == "" {
		return "", errors.New("Web probe requires one typed WEB_ENDPOINT reference")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		parsed.Opaque != "" || strings.ContainsAny(parsed.Path, "\r\n") {
		return "", errors.New("Web endpoint must be an exact HTTPS URL without credentials, query parameters or fragments")
	}
	return parsed.String(), nil
}
