package toolgateway

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/modelgateway"
)

const maxPassiveResponseBytes = 256 << 10

var htmlTitlePattern = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var htmlDescriptionPattern = regexp.MustCompile(`(?is)<meta[^>]+name=["']description["'][^>]+content=["']([^"']*)["']`)

type WebPassiveMetadataHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewWebPassiveMetadataHandler() *WebPassiveMetadataHandler {
	return &WebPassiveMetadataHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

func (h *WebPassiveMetadataHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil {
		return nil, ErrToolUnavailable
	}
	if len(request.TargetRefs) != 1 {
		return nil, errors.New("passive web metadata accepts exactly one authorized target per invocation")
	}
	target, err := webTargetURL(request.TargetRefs[0])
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
		return nil, fmt.Errorf("target URL rejected by outbound network policy: %w", err)
	}
	if client == nil {
		return nil, errors.New("passive metadata HTTP client is unavailable")
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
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
	response, err := safeClient.Do(req)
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
		"web_security_review": inspectWebResponse(response),
		"response": map[string]any{
			"status_code":      response.StatusCode,
			"final_url":        response.Request.URL.String(),
			"headers":          headers,
			"body_sha256":      hex.EncodeToString(hash[:]),
			"body_bytes":       len(body),
			"body_truncated":   truncated,
			"raw_body_excerpt_returned": false,
			"html_title":       title,
			"meta_description": description,
		},
		"limitations": []string{
			"Only one HTTPS GET request to the exact authorized origin was sent.",
			"No links, forms, query parameters, subdomains or API routes were crawled.",
			"No exploit payloads, authentication attempts or state-changing requests were made.",
		},
	}
	return json.Marshal(result)
}

// inspectWebResponse extracts passive security posture observations from one
// already-authorized HTTP response. Cookie values are deliberately never returned.
func inspectWebResponse(response *http.Response) map[string]any {
	if response == nil {
		return map[string]any{"status": "UNAVAILABLE", "observations": []map[string]string{}, "cookies": []map[string]any{}}
	}
	observations := make([]map[string]string, 0)
	add := func(code, header, observation string) {
		observations = append(observations, map[string]string{
			"code": code, "header": header, "observation": observation,
		})
	}
	h := response.Header
	hsts := strings.TrimSpace(h.Get("Strict-Transport-Security"))
	if hsts == "" {
		add("HSTS_HEADER_MISSING", "Strict-Transport-Security", "The sampled HTTPS response did not include an HSTS header.")
	} else {
		maxAgeMatch := regexp.MustCompile(`(?i)(^|;)\s*max-age\s*=\s*(\d+)`).FindStringSubmatch(hsts)
		maxAge := int64(0)
		if len(maxAgeMatch) == 3 {
			maxAge, _ = strconv.ParseInt(maxAgeMatch[2], 10, 64)
		}
		if maxAge <= 0 {
			add("HSTS_MAX_AGE_WEAK", "Strict-Transport-Security", "The sampled HSTS value does not show a positive max-age.")
		}
	}
	csp := strings.TrimSpace(h.Get("Content-Security-Policy"))
	if csp == "" {
		add("CSP_HEADER_MISSING", "Content-Security-Policy", "The sampled response did not include a Content-Security-Policy header.")
	}
	if strings.TrimSpace(h.Get("X-Content-Type-Options")) == "" {
		add("NOSNIFF_HEADER_MISSING", "X-Content-Type-Options", "The sampled response did not include X-Content-Type-Options.")
	} else if !strings.EqualFold(strings.TrimSpace(h.Get("X-Content-Type-Options")), "nosniff") {
		add("NOSNIFF_HEADER_WEAK", "X-Content-Type-Options", "The sampled X-Content-Type-Options value is not nosniff.")
	}
	frameAncestors := regexp.MustCompile(`(?i)(^|;)\s*frame-ancestors\s+`).MatchString(csp)
	if strings.TrimSpace(h.Get("X-Frame-Options")) == "" && !frameAncestors {
		add("FRAME_PROTECTION_MISSING", "X-Frame-Options/Content-Security-Policy", "The sampled response did not declare X-Frame-Options or CSP frame-ancestors.")
	}
	if strings.TrimSpace(h.Get("Referrer-Policy")) == "" {
		add("REFERRER_POLICY_MISSING", "Referrer-Policy", "The sampled response did not include a Referrer-Policy header.")
	}
	if strings.TrimSpace(h.Get("Permissions-Policy")) == "" {
		add("PERMISSIONS_POLICY_MISSING", "Permissions-Policy", "The sampled response did not include a Permissions-Policy header.")
	}

	tlsReview := inspectTLSConnection(response.TLS)
	if tlsReview != nil {
		if tlsObservations, ok := tlsReview["observations"].([]map[string]string); ok {
			observations = append(observations, tlsObservations...)
		}
	}

	cookies := make([]map[string]any, 0)
	for _, cookie := range response.Cookies() {
		sameSite := "UNSPECIFIED"
		switch cookie.SameSite {
		case http.SameSiteStrictMode:
			sameSite = "STRICT"
		case http.SameSiteLaxMode:
			sameSite = "LAX"
		case http.SameSiteNoneMode:
			sameSite = "NONE"
		}
		cookies = append(cookies, map[string]any{
			"name": cookie.Name, "domain": cookie.Domain, "path": cookie.Path,
			"secure": cookie.Secure, "http_only": cookie.HttpOnly, "same_site": sameSite,
		})
		if !cookie.Secure {
			add("COOKIE_SECURE_FLAG_MISSING", "Set-Cookie", "Cookie "+cookie.Name+" does not set the Secure attribute.")
		}
		if !cookie.HttpOnly {
			add("COOKIE_HTTPONLY_FLAG_MISSING", "Set-Cookie", "Cookie "+cookie.Name+" does not set the HttpOnly attribute.")
		}
		if sameSite == "UNSPECIFIED" {
			add("COOKIE_SAMESITE_UNSPECIFIED", "Set-Cookie", "Cookie "+cookie.Name+" does not declare a SameSite attribute.")
		}
		if sameSite == "NONE" && !cookie.Secure {
			add("COOKIE_SAMESITE_NONE_WITHOUT_SECURE", "Set-Cookie", "Cookie "+cookie.Name+" uses SameSite=None without Secure.")
		}
	}
	return map[string]any{
		"status": "PASSIVE_OBSERVATIONS",
		"observation_count": len(observations),
		"observations": observations,
		"tls": tlsReview,
		"cookies": cookies,
		"note": "TLS, header and cookie observations describe this single response only; they do not prove an exploitable vulnerability or represent other routes and subdomains.",
	}
}

// inspectTLSConnection records the negotiated TLS posture and the leaf
// certificate metadata from the already-authorized HTTPS response. It never
// exports certificate raw bytes, private key material, or full trust chains.
func inspectTLSConnection(state *tls.ConnectionState) map[string]any {
	if state == nil {
		return nil
	}
	observations := make([]map[string]string, 0)
	add := func(code, observation string) {
		observations = append(observations, map[string]string{
			"code": code, "header": "TLS", "observation": observation,
		})
	}
	protocol := tls.VersionName(state.Version)
	if state.Version < tls.VersionTLS12 {
		add("TLS_PROTOCOL_LEGACY", "The negotiated TLS protocol is older than TLS 1.2.")
	}
	result := map[string]any{
		"protocol": protocol,
		"cipher_suite": tls.CipherSuiteName(state.CipherSuite),
		"server_name": safeExcerpt(state.ServerName, 253),
		"peer_certificate_count": len(state.PeerCertificates),
		"verified_chain_count": len(state.VerifiedChains),
		"observations": observations,
	}
	if len(state.VerifiedChains) == 0 {
		add("TLS_CERTIFICATE_CHAIN_UNVERIFIED", "The client did not report a verified certificate chain for this TLS connection.")
	}
	if len(state.PeerCertificates) == 0 {
		result["observations"] = observations
		return result
	}
	certificate := state.PeerCertificates[0]
	now := time.Now()
	if now.Before(certificate.NotBefore) {
		add("TLS_CERTIFICATE_NOT_YET_VALID", "The leaf certificate is not yet within its validity period.")
	}
	if now.After(certificate.NotAfter) {
		add("TLS_CERTIFICATE_EXPIRED", "The leaf certificate is past its NotAfter time.")
	}
	if certificate.SignatureAlgorithm == x509.MD2WithRSA || certificate.SignatureAlgorithm == x509.MD5WithRSA ||
		certificate.SignatureAlgorithm == x509.SHA1WithRSA || certificate.SignatureAlgorithm == x509.ECDSAWithSHA1 {
		add("TLS_CERTIFICATE_WEAK_SIGNATURE", "The leaf certificate uses a legacy signature algorithm.")
	}
	keyAlgorithm := certificate.PublicKeyAlgorithm.String()
	keyBits := 0
	switch publicKey := certificate.PublicKey.(type) {
	case *rsa.PublicKey:
		if publicKey.N != nil {
			keyBits = publicKey.N.BitLen()
		}
		if keyBits > 0 && keyBits < 2048 {
			add("TLS_CERTIFICATE_WEAK_RSA_KEY", "The leaf certificate RSA public key is smaller than 2048 bits.")
		}
	case *ecdsa.PublicKey:
		if publicKey.Curve != nil {
			keyBits = publicKey.Curve.Params().BitSize
			if keyBits > 0 && keyBits < 256 {
				add("TLS_CERTIFICATE_WEAK_EC_KEY", "The leaf certificate elliptic-curve key is smaller than 256 bits.")
			}
		}
	}
	subjectAltNames := make([]string, 0, min(len(certificate.DNSNames)+len(certificate.IPAddresses), 32))
	for _, name := range certificate.DNSNames {
		if len(subjectAltNames) == 32 { break }
		subjectAltNames = append(subjectAltNames, safeExcerpt(name, 253))
	}
	for _, address := range certificate.IPAddresses {
		if len(subjectAltNames) == 32 { break }
		subjectAltNames = append(subjectAltNames, address.String())
	}
	result["certificate"] = map[string]any{
		"subject": safeExcerpt(certificate.Subject.String(), 512),
		"issuer": safeExcerpt(certificate.Issuer.String(), 512),
		"not_before": certificate.NotBefore.UTC(),
		"not_after": certificate.NotAfter.UTC(),
		"signature_algorithm": certificate.SignatureAlgorithm.String(),
		"public_key_algorithm": keyAlgorithm,
		"public_key_bits": keyBits,
		"dns_and_ip_sans": subjectAltNames,
		"san_count": len(certificate.DNSNames) + len(certificate.IPAddresses),
	}
	result["observations"] = observations
	return result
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
