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
	"sort"
	"strconv"
	"strings"

	"github.com/shihao101/guiche/internal/modelgateway"
)


type HTTPIdentityResolver interface {
	ResolveHTTPAuth(context.Context, string, string, string) (scheme, username, secret, targetOrigin string, err error)
}

type APISafeEndpointProbeHandler struct {
	clientFactory func(string) (*http.Client, error)
	identityResolver HTTPIdentityResolver
	domain string
	capabilityKey string
}

func NewAPISafeEndpointProbeHandler(resolvers ...HTTPIdentityResolver) *APISafeEndpointProbeHandler {
	var resolver HTTPIdentityResolver
	if len(resolvers) > 0 { resolver = resolvers[0] }
	return NewDomainHTTPSProbeHandler("API", "api.safe_endpoint_probe", resolver)
}

func NewDomainHTTPSProbeHandler(domain, capabilityKey string, resolver HTTPIdentityResolver) *APISafeEndpointProbeHandler {
	return &APISafeEndpointProbeHandler{
		domain: domain, capabilityKey: capabilityKey, identityResolver: resolver,
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

func (h *APISafeEndpointProbeHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil { return nil, ErrInvalidRequest }
	expectedDomain, expectedCapability := h.domain, h.capabilityKey
	if expectedDomain == "" { expectedDomain = "API" }
	if expectedCapability == "" { expectedCapability = "api.safe_endpoint_probe" }
	if request.Domain != expectedDomain || request.CapabilityKey != expectedCapability ||
		len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}
	method, identityID, err := apiProbeOptions(request.Parameters)
	if err != nil {
		return nil, err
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
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	requestCtx := ctx
	req, err := http.NewRequestWithContext(requestCtx, method, target, nil)
	if err != nil {
		return nil, errors.New("could not build exact API endpoint GET request")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	authenticationSupplied := false
	authenticationScheme := ""
	if identityID != "" {
		if h.identityResolver == nil {
			return nil, ErrToolUnavailable
		}
		scheme, username, secret, targetOrigin, resolveErr := h.identityResolver.ResolveHTTPAuth(
			ctx, request.ProjectID, request.EngagementID, identityID,
		)
		if resolveErr != nil {
			return nil, fmt.Errorf("resolve project test identity: %w", resolveErr)
		}
		parsedTarget, parseErr := url.Parse(target)
		if parseErr != nil || parsedTarget == nil {
			return nil, ErrInvalidRequest
		}
		actualOrigin := strings.ToLower(parsedTarget.Scheme + "://" + parsedTarget.Host)
		if targetOrigin == "" || actualOrigin != targetOrigin || secret == "" {
			return nil, errors.New("test identity is not bound to this exact HTTPS origin")
		}
		switch scheme {
		case "BASIC":
			if username == "" { return nil, ErrInvalidRequest }
			req.SetBasicAuth(username, secret)
		case "BEARER":
			req.Header.Set("Authorization", "Bearer "+secret)
		default:
			return nil, ErrInvalidRequest
		}
		authenticationSupplied = true
		authenticationScheme = scheme
	}
	response, err := safeClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("single API endpoint GET failed: %w", err)
	}
	defer response.Body.Close()
	body, truncated, err := readToolResponseBody(response.Body, request.MaxOutputBytes)
	if err != nil {
		return nil, errors.New("could not read API endpoint response")
	}
	hash := sha256.Sum256(body)
	jsonShape := make([]map[string]any, 0)
	jsonShapeStatus := "UNAVAILABLE_TRUNCATED"
	if !truncated {
		jsonShapeStatus = "UNAVAILABLE_NON_JSON"
		jsonShape = apiJSONShape(body)
		if jsonShape != nil {
			jsonShapeStatus = "COMPLETE"
		}
	}
	topLevelKeys := apiJSONTopLevelKeys(body)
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
			"method": method, "redirects_followed": 0,
			"authentication_supplied": authenticationSupplied,
			"authentication_scheme": authenticationScheme,
			"test_identity_id": identityID,
			"query_parameters_supplied": false,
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
			"json_top_level_keys": topLevelKeys,
			"json_shape_status": jsonShapeStatus,
			"json_shape": jsonShape,
		},
		"security_review": inspectWebResponse(response),
		"limitations": []string{
			"Exactly one HTTPS GET, HEAD or OPTIONS request selected by the AI was sent to the exact API_ENDPOINT reference already included in the Task and active authorization scope.",
			"Optional HTTP Basic or Bearer authentication is resolved from an active project Test Identity, scoped to the current Project and Engagement, and bound to the exact HTTPS origin. Plaintext credentials are not returned to the Agent or included in output.",
			"No cookies, query parameters, request body, caller-supplied headers, redirects, route discovery or state-changing requests were used.",
			"Only response metadata, a bounded body hash, JSON key names and bounded JSON value-type structure are retained; response values and raw body are not included.",
			"This observation does not establish authenticated authorization behavior or prove an exploitable vulnerability.",
			"Current shared outbound transport permits public-routable HTTPS hosts only; private, loopback and link-local targets are rejected and require a future scope-aware isolated executor.",
		},
	}
	return json.Marshal(result)
}

func apiJSONShape(body []byte) []map[string]any {
	var root any
	if len(body) == 0 || json.Unmarshal(body, &root) != nil {
		return nil
	}
	nodes := make([]map[string]any, 0)
	var visit func(any, string)
	visit = func(value any, path string) {
		entry := map[string]any{"path": path}
		nodes = append(nodes, entry)
		switch typed := value.(type) {
		case nil:
			entry["type"] = "null"
		case bool:
			entry["type"] = "boolean"
		case string:
			entry["type"] = "string"
		case float64:
			entry["type"] = "number"
		case []any:
			entry["type"] = "array"
			entry["item_count"] = len(typed)
			entry["sampled_items"] = len(typed)
			for index, item := range typed {
				visit(item, fmt.Sprintf("%s[%d]", path, index))
			}
		case map[string]any:
			entry["type"] = "object"
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			entry["keys"] = keys
			for _, key := range keys {
				visit(typed[key], apiJSONChildPath(path, key))
			}
		default:
			entry["type"] = "unknown"
		}
	}
	visit(root, "$")
	return nodes
}

func apiJSONTopLevelKeys(body []byte) []string {
	var object map[string]json.RawMessage
	if len(body) == 0 || json.Unmarshal(body, &object) != nil {
		return []string{}
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func apiJSONChildPath(parent, key string) string {
	if key != "" {
		valid := true
		for index, char := range key {
			if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
				char == '_' || (index > 0 && char >= '0' && char <= '9') {
				continue
			}
			valid = false
			break
		}
		if valid {
			return parent + "." + key
		}
	}
	return parent + "[" + strconv.Quote(key) + "]"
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

func apiProbeMethod(parameters map[string]any) (string, error) {
	method, _, err := apiProbeOptions(parameters)
	return method, err
}

func apiProbeOptions(parameters map[string]any) (string, string, error) {
	method := http.MethodGet
	identityID := ""
	for key, raw := range parameters {
		switch key {
		case "method":
			value, ok := raw.(string)
			if !ok { return "", "", ErrInvalidRequest }
			switch strings.ToUpper(strings.TrimSpace(value)) {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				method = strings.ToUpper(strings.TrimSpace(value))
			default:
				return "", "", ErrInvalidRequest
			}
		case "test_identity_id":
			value, ok := raw.(string)
			if !ok || strings.TrimSpace(value) == "" { return "", "", ErrInvalidRequest }
			identityID = strings.TrimSpace(value)
		default:
			return "", "", ErrInvalidRequest
		}
	}
	return method, identityID, nil
}
