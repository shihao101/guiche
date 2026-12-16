package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type webProbeRoundTripper func(*http.Request) (*http.Response, error)

func (roundTripper webProbeRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTripper(request)
}

func TestWebEndpointURLRequiresExactHTTPSReference(t *testing.T) {
	valid, err := webEndpointURL("WEB_ENDPOINT:https://www.example.test/account/profile")
	if err != nil || valid != "https://www.example.test/account/profile" {
		t.Fatalf("valid Web endpoint rejected: value=%q err=%v", valid, err)
	}
	for _, reference := range []string{
		"DOMAIN:example.test", "WEB_ENDPOINT:http://www.example.test/",
		"WEB_ENDPOINT:https://user:secret@www.example.test/",
		"WEB_ENDPOINT:https://www.example.test/?token=secret",
		"WEB_ENDPOINT:https://www.example.test/#fragment", "WEB_ENDPOINT:",
	} {
		if _, err := webEndpointURL(reference); err == nil {
			t.Errorf("unsafe Web endpoint accepted: %q", reference)
		}
	}
}

func TestWebSafeEndpointProbeUsesAISelectedMethodAndReturnsMetadataOnly(t *testing.T) {
	calls := 0
	handler := &WebSafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			return &http.Client{Transport: webProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodOptions || request.URL.RawQuery != "" || request.Body != nil {
					t.Fatalf("unexpected Web probe request: method=%s url=%s", request.Method, request.URL)
				}
				for _, header := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
					if request.Header.Get(header) != "" { t.Fatalf("unexpected sensitive request header %s", header) }
				}
				headers := make(http.Header)
				headers.Set("Content-Type", "application/json")
				headers.Set("Access-Control-Allow-Origin", "*")
				headers.Set("Access-Control-Allow-Methods", "GET, OPTIONS")
				headers.Set("Strict-Transport-Security", "max-age=31536000")
				return &http.Response{
					StatusCode: http.StatusNoContent, Header: headers,
					Body: io.NopCloser(strings.NewReader(`{"secret":"response-value","profile":"profile-secret-value"}`)),
					Request: request,
				}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{
		Domain: "WEB", CapabilityKey: "web.safe_endpoint_probe",
		TargetRefs: []string{"WEB_ENDPOINT:https://www.example.test/account/profile"},
		Parameters: map[string]any{"method":"OPTIONS"},
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("HTTP request count=%d, want 1", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatalf("decode output: %v", err) }
	if result["status"] != "WEB_ENDPOINT_OBSERVED" { t.Fatalf("unexpected status: %#v", result["status"]) }
	request := result["request"].(map[string]any)
	if request["method"] != "OPTIONS" || request["authentication_supplied"] != false {
		t.Fatalf("AI-selected method or unauthenticated contract lost: %#v", request)
	}
	response := result["response"].(map[string]any)
	headers := response["headers"].(map[string]any)
	if headers["Access-Control-Allow-Origin"] != "*" || response["status_code"] != float64(http.StatusNoContent) {
		t.Fatalf("Web response metadata missing: %#v", response)
	}
	if strings.Contains(string(output), "response-value") || strings.Contains(string(output), "profile-secret-value") {
		t.Fatalf("raw response values leaked into metadata: %s", output)
	}
}

func TestWebSafeEndpointProbeRejectsOutOfContractRequests(t *testing.T) {
	factoryCalls := 0
	handler := &WebSafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			factoryCalls++
			return nil, errors.New("should not be called")
		},
	}
	valid := Request{Domain:"WEB",CapabilityKey:"web.safe_endpoint_probe",TargetRefs:[]string{"WEB_ENDPOINT:https://www.example.test/"}}
	cases := []Request{
		{Domain:"API",CapabilityKey:valid.CapabilityKey,TargetRefs:valid.TargetRefs},
		{Domain:"WEB",CapabilityKey:"web.passive_surface_review",TargetRefs:valid.TargetRefs},
		{Domain:"WEB",CapabilityKey:valid.CapabilityKey,TargetRefs:[]string{valid.TargetRefs[0],valid.TargetRefs[0]}},
		{Domain:"WEB",CapabilityKey:valid.CapabilityKey,TargetRefs:valid.TargetRefs,Parameters:map[string]any{"method":"POST"}},
	}
	for _, request := range cases {
		if _, err := handler.Execute(context.Background(),request); !errors.Is(err,ErrInvalidRequest) {
			t.Errorf("out-of-contract request was not rejected: %v",err)
		}
	}
	if factoryCalls!=0 { t.Fatalf("client factory called %d times for invalid requests",factoryCalls) }
}
