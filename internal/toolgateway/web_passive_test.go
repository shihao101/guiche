package toolgateway

import (
	"context"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestInspectWebResponseReportsMissingHeadersAndCookieFlags(t *testing.T) {
	headers := make(http.Header)
	headers.Add("Set-Cookie", "session=synthetic-secret-value; Path=/; SameSite=None")
	response := &http.Response{Header: headers}

	review := inspectWebResponse(response)
	if review["status"] != "PASSIVE_OBSERVATIONS" {
		t.Fatalf("unexpected review status: %#v", review["status"])
	}
	observations, ok := review["observations"].([]map[string]string)
	if !ok {
		t.Fatalf("unexpected observations type: %T", review["observations"])
	}
	codes := make(map[string]bool)
	for _, item := range observations {
		codes[item["code"]] = true
	}
	for _, code := range []string{
		"HSTS_HEADER_MISSING",
		"CSP_HEADER_MISSING",
		"NOSNIFF_HEADER_MISSING",
		"FRAME_PROTECTION_MISSING",
		"REFERRER_POLICY_MISSING",
		"PERMISSIONS_POLICY_MISSING",
		"COOKIE_SECURE_FLAG_MISSING",
		"COOKIE_HTTPONLY_FLAG_MISSING",
		"COOKIE_SAMESITE_NONE_WITHOUT_SECURE",
	} {
		if !codes[code] {
			t.Errorf("expected observation %s, got %v", code, codes)
		}
	}
	encoded, err := json.Marshal(review)
	if err != nil {
		t.Fatalf("marshal review: %v", err)
	}
	if strings.Contains(string(encoded), "synthetic-secret-value") {
		t.Fatal("cookie value must never be included in passive review output")
	}
}

func TestInspectWebResponseAcceptsSecureHeaderAndCookieFixture(t *testing.T) {
	headers := make(http.Header)
	headers.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	headers.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("X-Frame-Options", "DENY")
	headers.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	headers.Set("Permissions-Policy", "camera=(), microphone=()")
	headers.Add("Set-Cookie", "session=synthetic-secret-value; Path=/; Secure; HttpOnly; SameSite=Lax")
	response := &http.Response{Header: headers}

	review := inspectWebResponse(response)
	observations, ok := review["observations"].([]map[string]string)
	if !ok {
		t.Fatalf("unexpected observations type: %T", review["observations"])
	}
	if len(observations) != 0 {
		t.Fatalf("secure synthetic response should not trigger observations: %#v", observations)
	}
	cookies, ok := review["cookies"].([]map[string]any)
	if !ok || len(cookies) != 1 {
		t.Fatalf("unexpected cookie metadata: %#v", review["cookies"])
	}
	if cookies[0]["name"] != "session" || cookies[0]["secure"] != true ||
		cookies[0]["http_only"] != true || cookies[0]["same_site"] != "LAX" {
		t.Fatalf("unexpected cookie attributes: %#v", cookies[0])
	}
}

func TestInspectWebResponseNilIsSafe(t *testing.T) {
	review := inspectWebResponse(nil)
	if review["status"] != "UNAVAILABLE" {
		t.Fatalf("unexpected nil response status: %#v", review["status"])
	}
}

func TestInspectTLSConnectionReportsLegacyProtocolAndUnverifiedChain(t *testing.T) {
	review := inspectTLSConnection(&tls.ConnectionState{Version: tls.VersionTLS10})
	if review == nil || review["protocol"] != "TLS 1.0" {
		t.Fatalf("unexpected TLS review: %#v", review)
	}
	observations, ok := review["observations"].([]map[string]string)
	if !ok {
		t.Fatalf("unexpected TLS observations type: %T", review["observations"])
	}
	codes := make(map[string]bool)
	for _, item := range observations {
		codes[item["code"]] = true
	}
	for _, code := range []string{"TLS_PROTOCOL_LEGACY", "TLS_CERTIFICATE_CHAIN_UNVERIFIED"} {
		if !codes[code] {
			t.Errorf("expected TLS observation %s, got %v", code, codes)
		}
	}
}

func TestInspectTLSConnectionReportsExpiredWeakLeafCertificate(t *testing.T) {
	certificate := &x509.Certificate{
		NotBefore: time.Now().Add(-48 * time.Hour),
		NotAfter: time.Now().Add(-24 * time.Hour),
		SignatureAlgorithm: x509.SHA1WithRSA,
		PublicKeyAlgorithm: x509.RSA,
		PublicKey: &rsa.PublicKey{N: big.NewInt(3), E: 3},
		DNSNames: []string{"assessment.example.test"},
	}
	review := inspectTLSConnection(&tls.ConnectionState{
		Version: tls.VersionTLS12,
		PeerCertificates: []*x509.Certificate{certificate},
	})
	if review == nil {
		t.Fatal("expected TLS review")
	}
	observations, ok := review["observations"].([]map[string]string)
	if !ok {
		t.Fatalf("unexpected TLS observations type: %T", review["observations"])
	}
	codes := make(map[string]bool)
	for _, item := range observations {
		codes[item["code"]] = true
	}
	for _, code := range []string{
		"TLS_CERTIFICATE_CHAIN_UNVERIFIED",
		"TLS_CERTIFICATE_EXPIRED",
		"TLS_CERTIFICATE_WEAK_SIGNATURE",
		"TLS_CERTIFICATE_WEAK_RSA_KEY",
	} {
		if !codes[code] {
			t.Errorf("expected TLS observation %s, got %v", code, codes)
		}
	}
	metadata, ok := review["certificate"].(map[string]any)
	if !ok || metadata["san_count"] != 1 {
		t.Fatalf("unexpected certificate metadata: %#v", review["certificate"])
	}
}


func TestWebPassiveMetadataDoesNotFollowCrossTargetRedirect(t *testing.T) {
	var destinationHits atomic.Int32
	destination := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		destinationHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, destination.URL, http.StatusFound)
	}))
	defer source.Close()
	handler := &WebPassiveMetadataHandler{
		clientFactory: func(string) (*http.Client, error) { return source.Client(), nil },
	}
	output, err := handler.Execute(context.Background(), Request{TargetRefs: []string{"URL:" + source.URL}})
	if err != nil { t.Fatalf("execute passive metadata: %v", err) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatalf("decode output: %v", err) }
	response, ok := result["response"].(map[string]any)
	if !ok || response["status_code"] != float64(http.StatusFound) {
		t.Fatalf("expected original redirect response, got %#v", result["response"])
	}
	if destinationHits.Load() != 0 { t.Fatalf("followed cross-target redirect (%d requests)", destinationHits.Load()) }
	if response["raw_body_excerpt_returned"] != false { t.Fatalf("raw response excerpt unexpectedly returned: %#v", response) }
}


func TestWebPassiveMetadataUsesCallerCancellationWithoutHiddenTimeout(t *testing.T) {
	entered := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(entered)
		<-request.Context().Done()
	}))
	defer server.Close()

	handler := &WebPassiveMetadataHandler{
		clientFactory: func(string) (*http.Client, error) { return server.Client(), nil },
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := handler.Execute(ctx, Request{TargetRefs: []string{"URL:" + server.URL}})
		result <- err
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("passive request did not reach the test server")
	}
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected caller cancellation to stop the passive request")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("passive request did not stop after caller cancellation")
	}
}
