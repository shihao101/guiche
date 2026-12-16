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

const maxCloudProbeResponseBytes = 64 << 10

type CloudPublicResourceProbeHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewCloudPublicResourceProbeHandler() *CloudPublicResourceProbeHandler {
	return &CloudPublicResourceProbeHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

// Execute observes one exact authorized cloud resource URL without credentials,
// redirects, resource listing or response-body retention.
func (h *CloudPublicResourceProbeHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "CLOUD" || request.CapabilityKey != "cloud.public_resource_probe" || len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}
	target, err := cloudResourceEndpointURL(request.TargetRefs[0])
	if err != nil {
		return nil, err
	}
	method, err := cloudProbeMethod(request.Parameters)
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
		return nil, fmt.Errorf("cloud resource URL rejected by outbound network policy: %w", err)
	}
	if client == nil {
		return nil, errors.New("cloud resource probe HTTP client is unavailable")
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

	requestCtx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, method, target, nil)
	if err != nil {
		return nil, errors.New("could not build exact cloud resource request")
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-0")
	}
	response, err := safeClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("single cloud resource %s failed: %w", method, err)
	}
	defer response.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxCloudProbeResponseBytes+1))
	if readErr != nil {
		return nil, errors.New("could not read bounded cloud resource response")
	}
	truncated := len(body) > maxCloudProbeResponseBytes
	if truncated {
		body = body[:maxCloudProbeResponseBytes]
	}
	hash := sha256.Sum256(body)
	headers := make(map[string]string)
	for _, key := range []string{
		"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Cache-Control",
		"ETag", "Last-Modified", "Server", "WWW-Authenticate",
		"X-Amz-Bucket-Region", "X-Amz-Request-Id", "X-Ms-Request-Id",
		"X-Ms-Version", "X-Ms-Blob-Type", "X-Goog-Generation", "X-Goog-Storage-Class",
	} {
		if value := response.Header.Get(key); value != "" {
			headers[key] = safeExcerpt(value, 256)
		}
	}
	access := "INCONCLUSIVE"
	switch response.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
		access = "UNAUTHENTICATED_HTTP_ACCESSIBLE"
	case http.StatusUnauthorized, http.StatusForbidden:
		access = "ACCESS_DENIED"
	case http.StatusNotFound, http.StatusGone:
		access = "NOT_FOUND_OR_HIDDEN"
	}
	provider := "UNKNOWN"
	switch {
	case response.Header.Get("X-Amz-Request-Id") != "" || response.Header.Get("X-Amz-Bucket-Region") != "":
		provider = "AWS_COMPATIBLE"
	case response.Header.Get("X-Ms-Request-Id") != "" || response.Header.Get("X-Ms-Version") != "":
		provider = "AZURE_COMPATIBLE"
	case response.Header.Get("X-Goog-Generation") != "" || response.Header.Get("X-Goog-Storage-Class") != "":
		provider = "GOOGLE_CLOUD_COMPATIBLE"
	}
	result := map[string]any{
		"status": "CLOUD_RESOURCE_OBSERVED",
		"target_ref": request.TargetRefs[0],
		"provider_hint": provider,
		"access_observation": access,
		"request": map[string]any{
			"method": method, "range": req.Header.Get("Range"),
			"credentials_supplied": false, "cookies_supplied": false,
			"query_parameters_supplied": false, "request_body_supplied": false,
			"redirects_followed": 0,
		},
		"response": map[string]any{
			"status_code": response.StatusCode, "headers": headers,
			"body_bytes_captured": len(body), "body_truncated": truncated,
			"body_sha256": hex.EncodeToString(hash[:]),
		},
		"limitations": []string{
			"Exactly one unauthenticated HTTPS request was sent to the exact CLOUD_RESOURCE_ENDPOINT already included in the Task and active authorization scope.",
			"GET requests include Range: bytes=0-0; servers may ignore Range, but response capture remains capped at 64 KiB and raw content is never returned.",
			"No credentials, cookies, query parameters, request body, redirects, bucket/container listing, object enumeration or resource mutation were used.",
			"HTTP accessibility is an observation for this exact URL and method, not proof of cloud-account compromise, bucket-wide exposure or authorization behavior for other resources.",
			"Provider hints are inferred only from response headers and may be absent or spoofed.",
			"Private, loopback and link-local targets remain blocked by the shared outbound transport.",
		},
	}
	return json.Marshal(result)
}

func cloudResourceEndpointURL(reference string) (string, error) {
	kind, value, ok := strings.Cut(strings.TrimSpace(reference), ":")
	if !ok || !strings.EqualFold(kind, "CLOUD_RESOURCE_ENDPOINT") || value == "" {
		return "", errors.New("cloud resource probe requires one typed CLOUD_RESOURCE_ENDPOINT reference")
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		parsed.Opaque != "" || strings.ContainsAny(parsed.Path, "\r\n") {
		return "", errors.New("cloud resource endpoint must be an exact HTTPS URL without credentials, query parameters or fragments")
	}
	return parsed.String(), nil
}

func cloudProbeMethod(parameters map[string]any) (string, error) {
	if len(parameters) == 0 {
		return http.MethodHead, nil
	}
	if len(parameters) != 1 {
		return "", ErrInvalidRequest
	}
	value, ok := parameters["method"].(string)
	if !ok {
		return "", ErrInvalidRequest
	}
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case http.MethodHead:
		return http.MethodHead, nil
	case http.MethodGet:
		return http.MethodGet, nil
	default:
		return "", ErrInvalidRequest
	}
}
