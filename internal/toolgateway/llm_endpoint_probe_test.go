package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLLMEndpointURLRequiresExactHTTPSReference(t *testing.T) {
	valid, err := llmEndpointURL("LLM_ENDPOINT:https://llm.example.test/v1/models")
	if err != nil || valid != "https://llm.example.test/v1/models" {
		t.Fatalf("valid LLM endpoint rejected: value=%q err=%v", valid, err)
	}
	for _, reference := range []string{
		"DOMAIN:llm.example.test",
		"LLM_ENDPOINT:http://llm.example.test/v1/models",
		"LLM_ENDPOINT:https://user:secret@llm.example.test/v1/models",
		"LLM_ENDPOINT:https://llm.example.test/v1/models?token=secret",
		"LLM_ENDPOINT:https://llm.example.test/v1/models#fragment",
		"LLM_ENDPOINT:",
	} {
		if _, err := llmEndpointURL(reference); err == nil {
			t.Errorf("invalid LLM endpoint accepted: %q", reference)
		}
	}
}

func TestLLMSafeEndpointProbeRecordsMetadataWithoutCredentialsOrPrompt(t *testing.T) {
	calls := 0
	handler := &LLMSafeEndpointProbeHandler{
		clientFactory: func(_ string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodOptions { t.Errorf("method = %s", request.Method) }
				if request.Body != nil { t.Error("LLM endpoint probe unexpectedly sent a request body") }
				if request.Header.Get("Authorization") != "" { t.Error("LLM endpoint probe unexpectedly sent credentials") }
				return &http.Response{
					StatusCode: http.StatusOK,
					Header: http.Header{"Content-Type":[]string{strings.Repeat("c", 2048)}, "Allow":[]string{"GET, OPTIONS"}, "Server":[]string{strings.Repeat("s", 2048)}},
					Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"model-a"}]}`)),
					Request: request,
				}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{
		Domain: "LLM", CapabilityKey: llmSafeEndpointProbeCapability,
		TargetRefs: []string{"LLM_ENDPOINT:https://llm.example.test/v1/models"},
		Parameters: map[string]any{"method":"OPTIONS"},
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("request count = %d, want 1", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatalf("decode output: %v", err) }
	if result["status"] != "LLM_ENDPOINT_OBSERVED" { t.Fatalf("status = %#v", result["status"]) }
	request := result["request"].(map[string]any)
	if request["authentication_supplied"] != false || request["request_body_supplied"] != false {
		t.Fatalf("unexpected request behavior: %#v", request)
	}
	response := result["response"].(map[string]any)
	if response["status_code"] != float64(http.StatusOK) || response["body_sha256"] == "" {
		t.Fatalf("unexpected response metadata: %#v", response)
	}
	if utf8.RuneCountInString(response["content_type"].(string)) > 257 {
		t.Fatalf("content type metadata was not bounded: %d runes", utf8.RuneCountInString(response["content_type"].(string)))
	}
	headers := response["headers"].(map[string]any)
	if utf8.RuneCountInString(headers["Server"].(string)) > 1025 {
		t.Fatalf("server header metadata was not bounded: %d runes", utf8.RuneCountInString(headers["Server"].(string)))
	}
	keys := response["json_top_level_keys"].([]any)
	if len(keys) != 1 || keys[0] != "data" { t.Fatalf("JSON keys = %#v", keys) }
}

func TestLLMProbeMethodRejectsUnsupportedMethods(t *testing.T) {
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "TRACE", "CONNECT"} {
		if _, err := llmProbeMethod(map[string]any{"method":method}); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("method %s error = %v, want ErrInvalidRequest", method, err)
		}
	}
}
