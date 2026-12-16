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
		len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}
	method, err := apiProbeMethod(request.Parameters)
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
			"json_top_level_keys": topLevelKeys,
			"json_shape_status": jsonShapeStatus,
			"json_shape": jsonShape,
		},
		"security_review": inspectWebResponse(response),
		"limitations": []string{
			"Exactly one HTTPS GET, HEAD or OPTIONS request selected by the AI was sent to the exact API_ENDPOINT reference already included in the Task and active authorization scope.",
			"No credentials, cookies, query parameters, request body, custom method, redirects, route discovery or state-changing requests were used.",
			"Only response metadata, a bounded body hash, JSON key names and bounded JSON value-type structure are retained; response values and raw body are not included.",
			"This observation does not establish authenticated authorization behavior or prove an exploitable vulnerability.",
			"Current shared outbound transport permits public-routable HTTPS hosts only; private, loopback and link-local targets are rejected and require a future scope-aware isolated executor.",
		},
	}
	return json.Marshal(result)
}

const (
	apiJSONShapeMaxNodes = 256
	apiJSONShapeMaxDepth = 12
	apiJSONShapeMaxKeys = 64
	apiJSONShapeMaxArraySamples = 32
)

// apiJSONShape extracts bounded structural metadata from an untrusted API
// response. It never retains scalar values and caps recursion, node count,
// object keys and array samples independently of the response byte limit.
func apiJSONShape(body []byte) []map[string]any {
	var root any
	if len(body) == 0 || json.Unmarshal(body, &root) != nil {
		return nil
	}
	nodes := make([]map[string]any, 0)
	var visit func(any, string, int) bool
	visit = func(value any, path string, depth int) bool {
		if len(nodes) >= apiJSONShapeMaxNodes {
			return false
		}
		entry := map[string]any{"path": path}
		nodes = append(nodes, entry)
		if depth >= apiJSONShapeMaxDepth {
			entry["type"] = "depth_limit"
			return true
		}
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
			sampleCount := len(typed)
			if sampleCount > apiJSONShapeMaxArraySamples {
				sampleCount = apiJSONShapeMaxArraySamples
			}
			entry["sampled_items"] = sampleCount
			entry["omitted_items"] = len(typed) - sampleCount
			omittedNodes := 0
			for index := 0; index < sampleCount; index++ {
				if !visit(typed[index], fmt.Sprintf("%s[%d]", path, index), depth+1) {
					omittedNodes += sampleCount - index
					break
				}
			}
			if omittedNodes > 0 {
				entry["omitted_nodes"] = omittedNodes
			}
		case map[string]any:
			entry["type"] = "object"
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			keyCount := len(keys)
			if keyCount > apiJSONShapeMaxKeys {
				keyCount = apiJSONShapeMaxKeys
			}
			entry["keys"] = keys[:keyCount]
			entry["omitted_keys"] = len(keys) - keyCount
			omittedNodes := 0
			for _, key := range keys[:keyCount] {
				if !visit(typed[key], apiJSONChildPath(path, key), depth+1) {
					omittedNodes++
				}
			}
			if omittedNodes > 0 {
				entry["omitted_nodes"] = omittedNodes
			}
		default:
			entry["type"] = "unknown"
		}
		return true
	}
	visit(root, "$", 0)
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
	if len(keys) > apiJSONShapeMaxKeys {
		keys = keys[:apiJSONShapeMaxKeys]
	}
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
	if len(parameters) == 0 {
		return http.MethodGet, nil
	}
	if len(parameters) != 1 {
		return "", ErrInvalidRequest
	}
	value, ok := parameters["method"].(string)
	if !ok {
		return "", ErrInvalidRequest
	}
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case http.MethodGet:
		return http.MethodGet, nil
	case http.MethodHead:
		return http.MethodHead, nil
	case http.MethodOptions:
		return http.MethodOptions, nil
	default:
		return "", ErrInvalidRequest
	}
}
