package toolgateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/modelgateway"
)

const maxWellKnownResponseBytes = 128 << 10

type WebWellKnownResourceHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewWebWellKnownResourceHandler() *WebWellKnownResourceHandler {
	return &WebWellKnownResourceHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

// Execute retrieves exactly one fixed, public well-known resource from one
// explicitly authorized host. It never follows redirects or stores raw content.
func (h *WebWellKnownResourceHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "WEB" || request.CapabilityKey != "web.well_known_resource_review" ||
		len(request.TargetRefs) != 1 || len(request.Parameters) != 1 {
		return nil, ErrInvalidRequest
	}
	resource, ok := request.Parameters["resource"].(string)
	if !ok {
		return nil, ErrInvalidRequest
	}
	target, err := wellKnownResourceURL(request.TargetRefs[0], resource)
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
		return nil, err
	}
	if client == nil {
		return nil, errors.New("well-known resource HTTP client is unavailable")
	}
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	requestCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("could not build well-known resource request")
	}
	req.Header.Set("Accept", "text/plain,application/xml,application/json;q=0.8,*/*;q=0.1")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	response, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxWellKnownResponseBytes+1))
	if err != nil {
		return nil, errors.New("could not read bounded well-known resource response")
	}
	truncated := len(body) > maxWellKnownResponseBytes
	if truncated {
		body = body[:maxWellKnownResponseBytes]
	}
	hash := sha256.Sum256(body)
	headers := make(map[string]string)
	for _, key := range []string{"Content-Type", "Content-Length", "Last-Modified", "ETag", "Cache-Control"} {
		if value := response.Header.Get(key); value != "" {
			headers[key] = safeExcerpt(value, 512)
		}
	}
	finalURL := target
	if response.Request != nil && response.Request.URL != nil {
		finalURL = response.Request.URL.String()
	}
	result := map[string]any{
		"status": "WELL_KNOWN_RESOURCE_OBSERVED",
		"target_ref": request.TargetRefs[0],
		"resource": resource,
		"request": map[string]any{
			"method": "GET", "redirects_followed": 0,
			"fixed_path": true, "credentials_supplied": false,
			"query_parameters_supplied": false, "request_body_supplied": false,
		},
		"response": map[string]any{
			"status_code": response.StatusCode,
			"final_url": finalURL,
			"content_type": safeExcerpt(response.Header.Get("Content-Type"), 256),
			"headers": headers,
			"body_sha256": hex.EncodeToString(hash[:]),
			"body_bytes": len(body),
			"body_truncated": truncated,
		},
		"resource_summary": summarizeWellKnownResource(resource, body),
		"limitations": []string{
			"Exactly one HTTPS GET was sent to one fixed well-known path on the exact authorized host.",
			"No redirects, crawling, link following, alternate hostnames, credentials, query parameters or state-changing requests were used.",
			"Raw resource content and contact values are not returned; only bounded structural metadata and a content hash are retained.",
			"HTTP status, public resource declarations and path counts are observations, not proof of a vulnerability or complete asset inventory.",
		},
	}
	return json.Marshal(result)
}

func wellKnownResourceURL(reference, resource string) (string, error) {
	path := ""
	switch resource {
	case "security.txt":
		path = "/.well-known/security.txt"
	case "robots.txt":
		path = "/robots.txt"
	case "sitemap.xml":
		path = "/sitemap.xml"
	default:
		return "", ErrInvalidRequest
	}
	kind, _, ok := strings.Cut(strings.TrimSpace(reference), ":")
	if !ok {
		return "", errors.New("well-known resource requires a typed authorized host reference")
	}
	switch strings.ToUpper(kind) {
	case "IP", "DOMAIN", "SUBDOMAIN":
	default:
		return "", errors.New("well-known resource accepts only an exact IP, DOMAIN or SUBDOMAIN target")
	}
	base, err := webTargetURL(reference)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed == nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return "", errors.New("well-known resource requires an exact HTTPS host")
	}
	parsed.Path = path
	parsed.RawPath = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}

func summarizeWellKnownResource(resource string, body []byte) map[string]any {
	switch resource {
	case "robots.txt":
		counts := map[string]int{"user_agent": 0, "allow": 0, "disallow": 0, "sitemap": 0}
		for _, line := range strings.Split(string(body), "\n") {
			name, _, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "user-agent":
				counts["user_agent"]++
			case "allow":
				counts["allow"]++
			case "disallow":
				counts["disallow"]++
			case "sitemap":
				counts["sitemap"]++
			}
		}
		return map[string]any{
			"parser": "ROBOTS_TXT",
			"directive_counts": counts,
			"raw_directive_values_returned": false,
		}
	case "security.txt":
		fieldCounts := make(map[string]int)
		for _, line := range strings.Split(string(body), "\n") {
			name, _, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok || name == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			field := safeWellKnownFieldName(name)
			if field != "" {
				fieldCounts[field]++
			}
		}
		fields := make([]string, 0, len(fieldCounts))
		for name := range fieldCounts {
			fields = append(fields, name)
		}
		sortStrings(fields)
		return map[string]any{
			"parser": "SECURITY_TXT",
			"field_names": fields[:min(len(fields), 50)],
			"contact_values_returned": false,
			"contact_field_count": fieldCounts["contact"],
			"expires_field_count": fieldCounts["expires"],
			"policy_field_count": fieldCounts["policy"],
		}
	case "sitemap.xml":
		decoder := xml.NewDecoder(bytes.NewReader(body))
		locCount, absoluteURLCount, invalidURLCount := 0, 0, 0
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				invalidURLCount++
				break
			}
			start, ok := token.(xml.StartElement)
			if !ok || !strings.EqualFold(start.Name.Local, "loc") {
				continue
			}
			var location string
			if err := decoder.DecodeElement(&location, &start); err != nil {
				invalidURLCount++
				continue
			}
			locCount++
			parsed, err := url.Parse(strings.TrimSpace(location))
			if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				invalidURLCount++
				continue
			}
			absoluteURLCount++
		}
		return map[string]any{
			"parser": "SITEMAP_XML",
			"location_count": locCount,
			"absolute_http_url_count": absoluteURLCount,
			"invalid_location_count": invalidURLCount,
			"location_values_returned": false,
		}
	default:
		return map[string]any{"parser": "UNKNOWN"}
	}
}

func safeWellKnownFieldName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) == 0 || len(value) > 64 {
		return ""
	}
	for _, character := range value {
		if !((character >= 'a' && character <= 'z') ||
			(character >= '0' && character <= '9') || character == '-') {
			return ""
		}
	}
	return value
}

func sortStrings(values []string) {
	for i := 0; i < len(values); i++ {
		for j := i + 1; j < len(values); j++ {
			if values[j] < values[i] {
				values[i], values[j] = values[j], values[i]
			}
		}
	}
}
