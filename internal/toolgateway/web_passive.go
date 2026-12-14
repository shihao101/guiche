package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/modelgateway"
)

const maxPassiveResponseBytes = 256 << 10

var htmlTitlePattern = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var htmlDescriptionPattern = regexp.MustCompile(`(?is)<meta[^>]+name=["']description["'][^>]+content=["']([^"']*)["']`)

type WebPassiveMetadataHandler struct{}

func (WebPassiveMetadataHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if len(request.TargetRefs) != 1 {
		return nil, errors.New("passive web metadata accepts exactly one authorized target per invocation")
	}
	target, err := webTargetURL(request.TargetRefs[0])
	if err != nil {
		return nil, err
	}
	client, err := modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
	if err != nil {
		return nil, fmt.Errorf("target URL rejected by outbound network policy: %w", err)
	}
	requestCtx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("could not build passive HTTP request")
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.8,*/*;q=0.1")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("passive metadata request failed: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxPassiveResponseBytes+1))
	if err != nil {
		return nil, errors.New("could not read passive target response")
	}
	truncated := len(body) > maxPassiveResponseBytes
	if truncated {
		body = body[:maxPassiveResponseBytes]
	}
	hash := sha256.Sum256(body)
	content := string(body)
	title := ""
	if match := htmlTitlePattern.FindStringSubmatch(content); len(match) == 2 {
		title = cleanHTMLText(match[1], 240)
	}
	description := ""
	if match := htmlDescriptionPattern.FindStringSubmatch(content); len(match) == 2 {
		description = cleanHTMLText(match[1], 500)
	}
	headers := map[string]string{}
	for _, key := range []string{
		"Content-Type", "Content-Length", "Server", "Strict-Transport-Security",
		"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options",
		"Referrer-Policy", "Permissions-Policy",
	} {
		if value := response.Header.Get(key); value != "" {
			headers[key] = value
		}
	}
	result := map[string]any{
		"target_ref": request.TargetRefs[0],
		"request":    map[string]string{"method": "GET", "path": "/", "redirects_followed": "0"},
		"response": map[string]any{
			"status_code":      response.StatusCode,
			"final_url":        response.Request.URL.String(),
			"headers":          headers,
			"body_sha256":      hex.EncodeToString(hash[:]),
			"body_bytes":       len(body),
			"body_truncated":   truncated,
			"html_title":       title,
			"meta_description": description,
			"body_excerpt":     safeExcerpt(content, 2500),
		},
		"limitations": []string{
			"Only one HTTPS GET request to the exact authorized origin was sent.",
			"No links, forms, query parameters, subdomains or API routes were crawled.",
			"No exploit payloads, authentication attempts or state-changing requests were made.",
		},
	}
	return json.Marshal(result)
}

func webTargetURL(reference string) (string, error) {
	kind, value, ok := strings.Cut(strings.TrimSpace(reference), ":")
	if !ok {
		return "", errors.New("authorized target reference must be typed")
	}
	switch strings.ToUpper(kind) {
	case "IP":
		ip := net.ParseIP(value)
		if ip == nil {
			return "", errors.New("IP target reference must contain a valid IPv4 or IPv6 address")
		}
		if ip.To4() == nil {
			return "https://[" + ip.String() + "]/", nil
		}
		return "https://" + ip.String() + "/", nil
	case "DOMAIN", "SUBDOMAIN":
		if value == "" || strings.ContainsAny(value, "/?#@") {
			return "", errors.New("domain target reference is not an exact host")
		}
		parsed, err := url.Parse("https://" + value)
		if err != nil || parsed.Hostname() == "" || parsed.Port() != "" || parsed.User != nil || parsed.Path != "" {
			return "", errors.New("domain target reference must be a hostname without port or URL components")
		}
		return parsed.String() + "/", nil
	case "URL", "API_ENDPOINT":
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return "", errors.New("web URL target must be an exact HTTPS URL without credentials, query or fragment")
		}
		return parsed.String(), nil
	default:
		return "", errors.New("target type is not supported by passive Web metadata")
	}
}

func cleanHTMLText(value string, max int) string {
	value = regexp.MustCompile(`(?is)<[^>]+>`).ReplaceAllString(value, " ")
	return safeExcerpt(strings.Join(strings.Fields(value), " "), max)
}

func safeExcerpt(value string, max int) string {
	value = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' || r >= 0x20 {
			return r
		}
		return -1
	}, value)
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return value
}
