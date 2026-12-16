package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/evidence"
)

type apiProbeRoundTripper func(*http.Request) (*http.Response, error)

func (roundTripper apiProbeRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTripper(request)
}

func TestAPIEndpointURLRequiresExactHTTPSReference(t *testing.T) {
	valid, err := apiEndpointURL("API_ENDPOINT:https://api.example.test/v1/profile")
	if err != nil || valid != "https://api.example.test/v1/profile" {
		t.Fatalf("valid API endpoint rejected: value=%q err=%v", valid, err)
	}
	for _, reference := range []string{
		"DOMAIN:api.example.test",
		"API_ENDPOINT:http://api.example.test/v1/profile",
		"API_ENDPOINT:https://user:secret@api.example.test/v1/profile",
		"API_ENDPOINT:https://api.example.test/v1/profile?token=secret",
		"API_ENDPOINT:https://api.example.test/v1/profile#fragment",
		"API_ENDPOINT:",
	} {
		if _, err := apiEndpointURL(reference); err == nil {
			t.Errorf("unsafe API endpoint reference accepted: %q", reference)
		}
	}
}

func TestAPISafeEndpointProbeRetainsMetadataOnlyAndDoesNotFollowRedirects(t *testing.T) {
	calls := 0
	handler := &APISafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodGet || request.URL.RawQuery != "" || request.Body != nil {
					t.Fatalf("unexpected API probe request: method=%s url=%s", request.Method, request.URL)
				}
				headers := make(http.Header)
				headers.Set("Content-Type", "application/json")
				headers.Set("WWW-Authenticate", "Bearer")
				headers.Add("Set-Cookie", "session=synthetic-secret; Path=/; HttpOnly")
				return &http.Response{
					StatusCode: http.StatusOK,
					Header: headers,
					Body: io.NopCloser(strings.NewReader(`{"account":"demo","access_token":"response-secret"}`)),
					Request: request,
				}, nil
			})}, nil
		},
	}
	request := Request{
		Domain: "API", CapabilityKey: "api.safe_endpoint_probe",
		TargetRefs: []string{"API_ENDPOINT:https://api.example.test/v1/profile"},
	}
	output, err := handler.Execute(context.Background(), request)
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("HTTP request count = %d, want 1", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatalf("decode output: %v", err) }
	response := result["response"].(map[string]any)
	if response["status_code"] != float64(http.StatusOK) || response["body_truncated"] != false {
		t.Fatalf("unexpected response metadata: %#v", response)
	}
	keys := response["json_top_level_keys"].([]any)
	if len(keys) != 2 || keys[0] != "access_token" || keys[1] != "account" {
		t.Fatalf("unexpected JSON key inventory: %#v", keys)
	}
	if strings.Contains(string(output), "response-secret") || strings.Contains(string(output), "synthetic-secret") {
		t.Fatal("API response values or cookie values must not be retained")
	}
}

func TestAPISafeEndpointProbeRejectsOutOfContractRequests(t *testing.T) {
	factoryCalls := 0
	handler := &APISafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			factoryCalls++
			return nil, errors.New("should not be called")
		},
	}
	valid := Request{
		Domain: "API", CapabilityKey: "api.safe_endpoint_probe",
		TargetRefs: []string{"API_ENDPOINT:https://api.example.test/v1/profile"},
	}
	cases := []Request{
		{Domain: "WEB", CapabilityKey: valid.CapabilityKey, TargetRefs: valid.TargetRefs},
		{Domain: "API", CapabilityKey: "api.schema_review", TargetRefs: valid.TargetRefs},
		{Domain: "API", CapabilityKey: valid.CapabilityKey, TargetRefs: []string{valid.TargetRefs[0], valid.TargetRefs[0]}},
		{Domain: "API", CapabilityKey: valid.CapabilityKey, TargetRefs: valid.TargetRefs, Parameters: map[string]any{"method": "POST"}},
	}
	for _, request := range cases {
		if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("out-of-contract request was not rejected: err=%v", err)
		}
	}
	if factoryCalls != 0 { t.Fatalf("client factory called %d times for invalid requests", factoryCalls) }
}

func TestAPISafeEndpointProbeReturnsRedirectWithoutFollowing(t *testing.T) {
	calls := 0
	handler := &APISafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				headers := make(http.Header)
				headers.Set("Location", "https://outside.example.test/next")
				return &http.Response{
					StatusCode: http.StatusFound, Header: headers,
					Body: io.NopCloser(strings.NewReader("redirect")), Request: request,
				}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{
		Domain: "API", CapabilityKey: "api.safe_endpoint_probe",
		TargetRefs: []string{"API_ENDPOINT:https://api.example.test/v1/profile"},
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("redirect caused %d requests, want 1", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	response := result["response"].(map[string]any)
	if response["status_code"] != float64(http.StatusFound) {
		t.Fatalf("redirect response was not retained: %#v", response)
	}
}


func TestAPISafeEndpointProbeBoundsResponseAndJSONKeyMetadata(t *testing.T) {
	body := `{"payload":"` + strings.Repeat("S", maxAPIProbeResponseBytes) + `"}`
	handler := &APISafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header: make(http.Header),
					Body: io.NopCloser(strings.NewReader(body)),
					Request: request,
				}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{
		Domain: "API", CapabilityKey: "api.safe_endpoint_probe",
		TargetRefs: []string{"API_ENDPOINT:https://api.example.test/v1/large"},
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	response := result["response"].(map[string]any)
	if response["body_truncated"] != true || response["body_bytes"] != float64(maxAPIProbeResponseBytes) {
		t.Fatalf("response body was not bounded: %#v", response)
	}
	if strings.Contains(string(output), strings.Repeat("S", 256)) {
		t.Fatal("large response value leaked into metadata output")
	}

	longKey := strings.Repeat("K", 300)
	smallHandler := &APISafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header: make(http.Header),
					Body: io.NopCloser(strings.NewReader(`{"`+longKey+`":"value"}`)),
					Request: request,
				}, nil
			})}, nil
		},
	}
	smallOutput, err := smallHandler.Execute(context.Background(), Request{
		Domain: "API", CapabilityKey: "api.safe_endpoint_probe",
		TargetRefs: []string{"API_ENDPOINT:https://api.example.test/v1/metadata"},
	})
	if err != nil { t.Fatalf("Execute small response: %v", err) }
	if err := json.Unmarshal(smallOutput, &result); err != nil { t.Fatal(err) }
	response = result["response"].(map[string]any)
	keys := response["json_top_level_keys"].([]any)
	if len(keys) != 1 || utf8.RuneCountInString(keys[0].(string)) > 128 {
		t.Fatalf("JSON key metadata was not bounded: %#v", keys)
	}
}


type apiProbeEvidenceReader struct{}

func (apiProbeEvidenceReader) Read(context.Context, string, string) (evidence.Record, []byte, error) {
	return evidence.Record{}, nil, errors.New("no fixture evidence")
}

func TestBuiltinRegistryRegistersAPISafeEndpointProbe(t *testing.T) {
	registry, err := NewBuiltinRegistry(apiProbeEvidenceReader{}, &pgxpool.Pool{})
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	handler, ok := registry.Get("builtin.api.safe_endpoint_probe")
	if !ok || handler == nil {
		t.Fatal("API safe endpoint probe handler is missing from the production builtin registry")
	}
}
