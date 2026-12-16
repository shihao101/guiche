package toolgateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCloudResourceEndpointRequiresExactHTTPSReference(t *testing.T) {
	got, err := cloudResourceEndpointURL("CLOUD_RESOURCE_ENDPOINT:https://storage.example.test/bucket/object")
	if err != nil || got != "https://storage.example.test/bucket/object" {
		t.Fatalf("valid cloud endpoint rejected: %q %v", got, err)
	}
	for _, value := range []string{
		"URL:https://storage.example.test/object",
		"CLOUD_RESOURCE_ENDPOINT:http://storage.example.test/object",
		"CLOUD_RESOURCE_ENDPOINT:https://user:secret@storage.example.test/object",
		"CLOUD_RESOURCE_ENDPOINT:https://storage.example.test/object?sig=secret",
		"CLOUD_RESOURCE_ENDPOINT:https://storage.example.test/object#fragment",
	} {
		if _, err := cloudResourceEndpointURL(value); err == nil {
			t.Errorf("invalid cloud endpoint accepted: %q", value)
		}
	}
}

func TestCloudPublicResourceProbeUsesExactTargetAndMinimizesGET(t *testing.T) {
	calls := 0
	handler := &CloudPublicResourceProbeHandler{
		clientFactory: func(string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodGet || request.URL.String() != "https://storage.example.test/bucket/object" ||
					request.Header.Get("Range") != "bytes=0-0" || request.URL.RawQuery != "" || request.Body != nil {
					t.Fatalf("unexpected cloud request: %#v", request)
				}
				headers := make(http.Header)
				headers.Set("X-Amz-Request-Id", "synthetic-id")
				headers.Set("Content-Type", "application/octet-stream")
				return &http.Response{StatusCode:http.StatusPartialContent, Header:headers, Body:io.NopCloser(strings.NewReader("sensitive-cloud-body-marker")), Request:request}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{
		Domain:"CLOUD", CapabilityKey:"cloud.public_resource_probe",
		TargetRefs:[]string{"CLOUD_RESOURCE_ENDPOINT:https://storage.example.test/bucket/object"},
		Parameters:map[string]any{"method":"GET"},
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("request count=%d, want 1", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	if result["provider_hint"] != "AWS_COMPATIBLE" || result["access_observation"] != "UNAUTHENTICATED_HTTP_ACCESSIBLE" {
		t.Fatalf("unexpected cloud observation: %#v", result)
	}
	if strings.Contains(string(output), "sensitive-cloud-body-marker") {
		t.Fatalf("response values/body leaked into evidence: %s", output)
	}
}

func TestCloudPublicResourceProbeDoesNotFollowRedirects(t *testing.T) {
	handler := &CloudPublicResourceProbeHandler{
		clientFactory: func(string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				headers := make(http.Header)
				headers.Set("Location", "https://outside.example.test/object")
				return &http.Response{StatusCode:http.StatusFound, Header:headers, Body:io.NopCloser(strings.NewReader("")), Request:request}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{
		Domain:"CLOUD", CapabilityKey:"cloud.public_resource_probe",
		TargetRefs:[]string{"CLOUD_RESOURCE_ENDPOINT:https://storage.example.test/object"},
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	response := result["response"].(map[string]any)
	if response["status_code"] != float64(http.StatusFound) {
		t.Fatalf("redirect response not recorded: %#v", result)
	}
}

func TestCloudProbeMethodRejectsAnythingBeyondHEADAndGET(t *testing.T) {
	for _, method := range []string{"POST","PUT","PATCH","DELETE","OPTIONS","TRACE","CONNECT"} {
		if _, err := cloudProbeMethod(map[string]any{"method":method}); err == nil {
			t.Errorf("cloud method %q should be rejected", method)
		}
	}
	if method, err := cloudProbeMethod(nil); err != nil || method != http.MethodHead {
		t.Fatalf("default method=%q err=%v, want HEAD", method, err)
	}
	if _, err := cloudProbeMethod(map[string]any{"method":"GET","body":"payload"}); err == nil {
		t.Fatal("extra parameters should be rejected")
	}
}
