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
	shape := response["json_shape"].([]any)
	if response["json_shape_status"] != "COMPLETE" || len(shape) == 0 {
		t.Fatalf("complete JSON response did not produce structural metadata: %#v", response)
	}
	shapeText := string(output)
	for _, secret := range []string{"response-secret", "synthetic-secret", "demo"} {
		if strings.Contains(shapeText, secret) {
			t.Fatalf("API response or cookie value %q was retained", secret)
		}
	}
	if !strings.Contains(shapeText, "$.account") || !strings.Contains(shapeText, "$.access_token") {
		t.Fatalf("JSON field paths were not retained: %s", shapeText)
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


func TestAPISafeEndpointProbeUsesConfiguredResponseBudgetAndCompleteJSONMetadata(t *testing.T) {
	const configuredMaxBytes = 128
	body := `{"payload":"` + strings.Repeat("S", 512) + `"}`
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
		MaxOutputBytes: configuredMaxBytes,
	})
	if err != nil { t.Fatalf("Execute: %v", err) }
	var result map[string]any
	if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
	response := result["response"].(map[string]any)
	if response["body_truncated"] != true || response["body_bytes"] != float64(configuredMaxBytes) {
		t.Fatalf("configured response budget was not applied: %#v", response)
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
	if len(keys) != 1 || utf8.RuneCountInString(keys[0].(string)) != 300 {
		t.Fatalf("JSON key metadata was truncated: %#v", keys)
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

func TestAPIJSONShapeReportsAllTypesWithoutValues(t *testing.T) {
	body := []byte(`{"profile":{"email":"private@example.test","token":"supersecret"},"items":[{"id":1},{"id":2},{"id":3},{"id":4}]}`)
	shape := apiJSONShape(body)
	if len(shape) != 13 {
		t.Fatalf("unexpected JSON shape node count: %d", len(shape))
	}
	encoded, err := json.Marshal(shape)
	if err != nil {
		t.Fatal(err)
	}
	shapeText := string(encoded)
	for _, secret := range []string{"private@example.test", "supersecret"} {
		if strings.Contains(shapeText, secret) {
			t.Fatalf("JSON value leaked into structural metadata: %q", secret)
		}
	}
	if !strings.Contains(shapeText, "$.profile.email") || !strings.Contains(shapeText, `"type":"string"`) {
		t.Fatalf("nested JSON paths and types are missing: %s", shapeText)
	}
	if strings.Contains(shapeText, "omitted_items") {
		t.Fatalf("all array items should be represented: %s", shapeText)
	}
	if apiJSONShape([]byte(`{"incomplete":`)) != nil {
		t.Fatal("invalid JSON must not produce structural metadata")
	}
}

func TestAPIJSONShapeDoesNotApplyFixedDepthOrNodeCeilings(t *testing.T) {
	var nested any = "leaf"
	for i := 0; i < 16; i++ {
		nested = map[string]any{"child": nested}
	}
	body, err := json.Marshal(nested)
	if err != nil { t.Fatal(err) }
	shape := apiJSONShape(body)
	if len(shape) != 17 { t.Fatalf("nested shape nodes = %d, want 17", len(shape)) }

	wide := make(map[string]any, 256)
	for i := 0; i < 256; i++ {
		wide[fmt.Sprintf("key_%03d", i)] = map[string]any{"a": 1, "b": 2, "c": 3, "d": 4}
	}
	body, err = json.Marshal(wide)
	if err != nil { t.Fatal(err) }
	shape = apiJSONShape(body)
	if len(shape) <= 128 { t.Fatalf("wide shape unexpectedly lost object fields: %d nodes", len(shape)) }
}

func TestAPIJSONTopLevelKeysAreDeterministicWithoutCountCeiling(t *testing.T) {
	object := make(map[string]any, 150)
	for index := 0; index < 150; index++ {
		object[fmt.Sprintf("key_%03d", index)] = index
	}
	body, err := json.Marshal(object)
	if err != nil { t.Fatal(err) }
	keys := apiJSONTopLevelKeys(body)
	if len(keys) != 150 || keys[0] != "key_000" || keys[149] != "key_149" {
		t.Fatalf("top-level keys truncated or nondeterministic: count=%d first=%q last=%q", len(keys), keys[0], keys[len(keys)-1])
	}
}

func TestAPIJSONShapeUsesUnambiguousPathsForSpecialKeys(t *testing.T) {
	body := []byte(`{"profile.name":{"access/token":"secret"},"simple_key":{"value":true}}`)
	shape := apiJSONShape(body)
	paths := make(map[string]bool, len(shape))
	for _, node := range shape {
		paths[node["path"].(string)] = true
	}
	for _, path := range []string{`$["profile.name"]`, `$["profile.name"]["access/token"]`, "$.simple_key.value"} {
		if !paths[path] {
			t.Fatalf("JSON path %q missing from shape: %#v", path, paths)
		}
	}
	encoded, err := json.Marshal(shape)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") {
		t.Fatal("JSON value was included in structural metadata")
	}
}


func TestAPISafeEndpointProbeAllowsOnlyAISelectedReadOnlyMethods(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		t.Run(method, func(t *testing.T) {
			calls := 0
			handler := &APISafeEndpointProbeHandler{
				clientFactory: func(string) (*http.Client, error) {
					return &http.Client{Transport: apiProbeRoundTripper(func(request *http.Request) (*http.Response, error) {
						calls++
						if request.Method != method || request.Body != nil || request.URL.RawQuery != "" {
							t.Fatalf("unexpected request method=%s body=%v url=%s", request.Method, request.Body, request.URL)
						}
						return &http.Response{StatusCode:http.StatusNoContent, Header:make(http.Header), Body:io.NopCloser(strings.NewReader("")), Request:request}, nil
					})}, nil
				},
			}
			output, err := handler.Execute(context.Background(), Request{
				Domain:"API", CapabilityKey:"api.safe_endpoint_probe",
				TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/v1/resource"},
				Parameters:map[string]any{"method":method},
			})
			if err != nil { t.Fatalf("Execute: %v", err) }
			if calls != 1 { t.Fatalf("request count=%d, want 1", calls) }
			var result map[string]any
			if err := json.Unmarshal(output, &result); err != nil { t.Fatal(err) }
			request := result["request"].(map[string]any)
			if request["method"] != method { t.Fatalf("reported method=%v, want %s", request["method"], method) }
		})
	}
}

func TestAPIProbeMethodRejectsMutatingOrUnknownMethods(t *testing.T) {
	for _, method := range []string{"POST","PUT","PATCH","DELETE","TRACE","CONNECT","", "invalid"} {
		if _, err := apiProbeMethod(map[string]any{"method":method}); err == nil {
			t.Errorf("method %q should be rejected", method)
		}
	}
	if _, err := apiProbeMethod(map[string]any{"method":"GET","body":"payload"}); err == nil {
		t.Fatal("additional request parameters must be rejected")
	}
}

func TestBuiltinRegistryRegistersWebSafeEndpointProbe(t *testing.T) {
	registry, err := NewBuiltinRegistry(apiProbeEvidenceReader{}, &pgxpool.Pool{})
	if err != nil { t.Fatalf("NewBuiltinRegistry: %v", err) }
	handler, ok := registry.Get("builtin.web.safe_endpoint_probe")
	if !ok || handler == nil {
		t.Fatal("Web safe endpoint probe handler is missing from the production builtin registry")
	}
}

type staticHTTPIdentityResolver struct {
	scheme string
	username string
	secret string
	origin string
	projectID string
	engagementID string
	identityID string
	calls int
}

func (r *staticHTTPIdentityResolver) ResolveHTTPAuth(_ context.Context, projectID, engagementID, identityID string) (string,string,string,string,error) {
	r.calls++
	r.projectID,r.engagementID,r.identityID=projectID,engagementID,identityID
	return r.scheme,r.username,r.secret,r.origin,nil
}

func TestDomainHTTPSProbeUsesOnlyOriginBoundProjectIdentity(t *testing.T) {
	resolver:=&staticHTTPIdentityResolver{
		scheme:"BEARER",secret:"runtime-secret-never-persisted-in-output",
		origin:"https://api.example.test",
	}
	requests:=0
	handler:=NewDomainHTTPSProbeHandler("MOBILE_APP","mobile.backend_endpoint_probe",resolver)
	handler.clientFactory=func(string)(*http.Client,error) {
		return &http.Client{Transport:apiProbeRoundTripper(func(request *http.Request)(*http.Response,error) {
			requests++
			if got:=request.Header.Get("Authorization"); got!="Bearer runtime-secret-never-persisted-in-output" {
				t.Fatalf("wrong credential header %q",got)
			}
			if request.Method!=http.MethodGet || request.URL.RawQuery!="" || request.Body!=nil {
				t.Fatalf("unexpected authenticated request: method=%s url=%s",request.Method,request.URL)
			}
			return &http.Response{
				StatusCode:http.StatusOK,Header:make(http.Header),
				Body:io.NopCloser(strings.NewReader(`{"status":"ok"}`)),Request:request,
			},nil
		})},nil
	}
	output,err:=handler.Execute(context.Background(),Request{
		ProjectID:"project-1",EngagementID:"engagement-1",Domain:"MOBILE_APP",
		CapabilityKey:"mobile.backend_endpoint_probe",
		TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/v1/profile"},
		Parameters:map[string]any{"test_identity_id":"identity-1"},
	})
	if err!=nil { t.Fatalf("Execute: %v",err) }
	if requests!=1 || resolver.calls!=1 { t.Fatalf("requests=%d resolver calls=%d",requests,resolver.calls) }
	if resolver.projectID!="project-1" || resolver.engagementID!="engagement-1" || resolver.identityID!="identity-1" {
		t.Fatalf("identity resolution escaped the current execution context: %#v",resolver)
	}
	for _,secret:=range []string{"runtime-secret-never-persisted-in-output","Bearer runtime-secret"} {
		if strings.Contains(string(output),secret) { t.Fatalf("credential leaked into Tool output: %q",secret) }
	}
	if !strings.Contains(string(output),"identity-1") || !strings.Contains(string(output),"authentication_supplied") {
		t.Fatalf("Tool output omitted safe identity provenance: %s",output)
	}
}

func TestDomainHTTPSProbeRejectsIdentityBoundToDifferentOriginBeforeRequest(t *testing.T) {
	resolver:=&staticHTTPIdentityResolver{
		scheme:"BASIC",username:"tester",secret:"password",
		origin:"https://other.example.test",
	}
	requests:=0
	handler:=NewDomainHTTPSProbeHandler("MINI_PROGRAM","mini_program.backend_endpoint_probe",resolver)
	handler.clientFactory=func(string)(*http.Client,error) {
		return &http.Client{Transport:apiProbeRoundTripper(func(request *http.Request)(*http.Response,error) {
			requests++
			return nil,errors.New("must not send credentials to another origin")
		})},nil
	}
	_,err:=handler.Execute(context.Background(),Request{
		ProjectID:"project-1",EngagementID:"engagement-1",Domain:"MINI_PROGRAM",
		CapabilityKey:"mini_program.backend_endpoint_probe",
		TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/v1/profile"},
		Parameters:map[string]any{"test_identity_id":"identity-2"},
	})
	if err==nil { t.Fatal("cross-origin Test Identity was accepted") }
	if requests!=0 { t.Fatalf("credential was sent %d times to a different origin",requests) }
}

func TestDomainHTTPSProbeRejectsIdentityWithoutResolver(t *testing.T) {
	handler:=NewDomainHTTPSProbeHandler("CLOUD","cloud.api_endpoint_probe",nil)
	_,err:=handler.Execute(context.Background(),Request{
		Domain:"CLOUD",CapabilityKey:"cloud.api_endpoint_probe",
		TargetRefs:[]string{"API_ENDPOINT:https://cloud.example.test/v1/status"},
		Parameters:map[string]any{"test_identity_id":"identity-3"},
	})
	if !errors.Is(err,ErrToolUnavailable) {
		t.Fatalf("missing credential vault error=%v, want ErrToolUnavailable",err)
	}
}

func TestBuiltinRegistryRegistersAllAuthenticatedDomainEndpointProbes(t *testing.T) {
	registry,err:=NewBuiltinRegistryWithOptions(apiProbeEvidenceReader{},&pgxpool.Pool{},BuiltinRegistryOptions{})
	if err!=nil { t.Fatalf("NewBuiltinRegistryWithOptions: %v",err) }
	for _,key:=range []string{
		"builtin.api.safe_endpoint_probe",
		"builtin.mobile.backend_endpoint_probe",
		"builtin.mini_program.backend_endpoint_probe",
		"builtin.cloud.api_endpoint_probe",
		"builtin.llm.interaction_probe",
	} {
		if handler,ok:=registry.Get(key); !ok || handler==nil {
			t.Errorf("built-in runtime probe %q is not registered",key)
		}
	}
}


func TestBuiltinRegistryInjectsTestIdentityResolverIntoLLMInteractionHandler(t *testing.T) {
	resolver:=&staticHTTPIdentityResolver{scheme:"BEARER",secret:"runtime-secret",origin:"https://llm.example.test"}
	registry,err:=NewBuiltinRegistryWithOptions(apiProbeEvidenceReader{},&pgxpool.Pool{},BuiltinRegistryOptions{HTTPIdentityResolver:resolver})
	if err!=nil { t.Fatalf("NewBuiltinRegistryWithOptions: %v",err) }
	raw,ok:=registry.Get("builtin.llm.interaction_probe")
	if !ok { t.Fatal("LLM interaction handler missing from registry") }
	handler,ok:=raw.(*LLMInteractionProbeHandler)
	if !ok { t.Fatalf("unexpected handler type %T",raw) }
	handler.clientFactory=func(string)(*http.Client,error) {
		return &http.Client{Transport:apiProbeRoundTripper(func(request *http.Request)(*http.Response,error){
			if request.Header.Get("Authorization")!="Bearer runtime-secret" { t.Fatal("registry did not inject credential resolver") }
			return &http.Response{StatusCode:http.StatusOK,Header:make(http.Header),Body:io.NopCloser(strings.NewReader(`{"choices":[]}`)),Request:request},nil
		})},nil
	}
	_,err=handler.Execute(context.Background(),Request{
		ProjectID:"project-1",EngagementID:"engagement-1",Domain:"LLM",
		CapabilityKey:llmInteractionProbeCapability,
		TargetRefs:[]string{"LLM_ENDPOINT:https://llm.example.test/v1/chat/completions"},
		Parameters:map[string]any{"test_identity_id":"identity-1","model":"model","system_prompt":"test","user_prompt":"test"},
	})
	if err!=nil { t.Fatalf("LLM registry execution: %v",err) }
	if resolver.calls!=1 || resolver.identityID!="identity-1" { t.Fatalf("resolver not used by registered handler: %#v",resolver) }
}
