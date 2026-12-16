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

func TestAPIOpenAPIDocumentReviewSummarizesWithoutRetainingValues(t *testing.T) {
	calls := 0
	body := `{"openapi":"3.0.3","info":{"title":"demo","version":"1"},"servers":[{"url":"https://api.example.test"}],"security":[{"bearerAuth":[]}],"components":{"securitySchemes":{"bearerAuth":{"type":"http","scheme":"bearer"}}},"paths":{"/users":{"get":{"operationId":"listUsers","responses":{"200":{"description":"ok"}}},"post":{"security":[],"requestBody":{"required":true},"responses":{"201":{"description":"created"}}}}}}`
	handler := &APIOpenAPIDocumentReviewHandler{
		clientFactory: func(string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != http.MethodGet || request.URL.RawQuery != "" || request.Body != nil {
					t.Fatalf("unexpected request: %#v", request)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{Domain:"API", CapabilityKey:"api.openapi_document_review", TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json"}})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("request count = %d, want 1", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	if result["document_status"] != "PARSED" { t.Fatalf("document not parsed: %#v", result) }
	document := result["document"].(map[string]any)
	if document["operation_count"] != float64(2) || document["anonymous_operations"] != float64(1) || document["secured_operations"] != float64(1) {
		t.Fatalf("unexpected API surface summary: %#v", document)
	}
	if strings.Contains(string(output), "listUsers") || strings.Contains(string(output), "created") || strings.Contains(string(output), "demo") {
		t.Fatalf("raw document values leaked into output: %s", output)
	}
}

func TestAPIOpenAPIDocumentReviewRejectsInvalidContractAndRedirects(t *testing.T) {
	factoryCalls := 0
	handler := &APIOpenAPIDocumentReviewHandler{clientFactory: func(string) (*http.Client, error) {
		factoryCalls++
		return nil, errors.New("should not be called")
	}}
	for _, request := range []Request{
		{Domain:"WEB", CapabilityKey:"api.openapi_document_review", TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json"}},
		{Domain:"API", CapabilityKey:"api.openapi_document_review", TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json"}, Parameters:map[string]any{"method":"POST"}},
		{Domain:"API", CapabilityKey:"api.openapi_document_review", TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json","API_ENDPOINT:https://api.example.test/other"}},
	} {
		if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("invalid request accepted: %v", err)
		}
	}
	if factoryCalls != 0 { t.Fatalf("invalid requests invoked client factory %d times", factoryCalls) }
}


func TestAPIOpenAPIDocumentReviewDoesNotFollowRedirect(t *testing.T) {
	calls := 0
	handler := &APIOpenAPIDocumentReviewHandler{
		clientFactory: func(string) (*http.Client, error) {
			return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
				calls++
				headers := make(http.Header)
				headers.Set("Location", "https://outside.example.test/openapi.json")
				return &http.Response{StatusCode:http.StatusFound, Header:headers, Body:io.NopCloser(strings.NewReader("redirect")), Request:request}, nil
			})}, nil
		},
	}
	output, err := handler.Execute(context.Background(), Request{Domain:"API", CapabilityKey:"api.openapi_document_review", TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json"}})
	if err != nil { t.Fatalf("Execute: %v", err) }
	if calls != 1 { t.Fatalf("redirect caused %d requests, want exactly one", calls) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	if result["document_status"] != "HTTP_NON_SUCCESS" { t.Fatalf("unexpected redirect status: %#v", result) }
}

func TestSummarizeOpenAPIDocumentSupportsYAML(t *testing.T) {
	document := []byte("openapi: 3.0.3\ninfo:\n  title: sample\n  version: '1'\npaths:\n  /health:\n    get:\n      responses:\n        '200':\n          description: ok\n")
	summary, err := summarizeOpenAPIDocument(document)
	if err != nil { t.Fatalf("summarize YAML: %v", err) }
	if summary["format"] != "OPENAPI_3" || summary["operation_count"] != 1 {
		t.Fatalf("unexpected YAML summary: %#v", summary)
	}
}
