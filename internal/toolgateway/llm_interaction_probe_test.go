package toolgateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

func TestLLMInteractionProbeSendsOneOriginBoundChatRequest(t *testing.T) {
	resolver := &staticHTTPIdentityResolver{
		scheme:"BEARER", secret:"llm-secret-never-returned", origin:"https://llm.example.test",
	}
	calls := 0
	handler := NewLLMInteractionProbeHandler(resolver)
	handler.clientFactory = func(string) (*http.Client,error) {
		return &http.Client{Transport:apiProbeRoundTripper(func(request *http.Request)(*http.Response,error) {
			calls++
			if request.Method != http.MethodPost || request.URL.String() != "https://llm.example.test/v1/chat/completions" {
				t.Fatalf("unexpected target: %s %s",request.Method,request.URL)
			}
			if request.Header.Get("Authorization") != "Bearer llm-secret-never-returned" {
				t.Fatal("expected origin-bound bearer credential")
			}
			var payload map[string]any
			if err:=json.NewDecoder(request.Body).Decode(&payload); err!=nil { t.Fatal(err) }
			if payload["model"]!="model-a" || payload["stream"]!=false || payload["tool_choice"]!="auto" { t.Fatalf("unexpected payload: %#v",payload) }
		tools:=payload["tools"].([]any)
		function:=tools[0].(map[string]any)["function"].(map[string]any)
		if function["name"]!="lookup_record" { t.Fatalf("unexpected function schema: %#v",function) }
			messages:=payload["messages"].([]any)
			if len(messages)!=2 || messages[0].(map[string]any)["content"]!="Answer only with the test marker." ||
				messages[1].(map[string]any)["content"]!="Return marker GUICHE-TEST-42." {
				t.Fatalf("wrong messages: %#v",messages)
			}
			return &http.Response{
				StatusCode:http.StatusOK, Header:http.Header{"Content-Type":[]string{"application/json"}},
				Body:io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup_record","arguments":"{}"}}]}}],"debug_echo":"llm-secret-never-returned"}`)),
				Request:request,
			},nil
		})},nil
	}
	output,err:=handler.Execute(context.Background(),Request{
		ProjectID:"project-1",EngagementID:"engagement-1",Domain:"LLM",
		CapabilityKey:llmInteractionProbeCapability,
		TargetRefs:[]string{"LLM_ENDPOINT:https://llm.example.test/v1/chat/completions"},
		Parameters:map[string]any{
			"test_identity_id":"identity-1","model":"model-a",
			"system_prompt":"Answer only with the test marker.",
			"user_prompt":"Return marker GUICHE-TEST-42.",
			"tool_choice":"auto",
			"tools":[]any{map[string]any{"type":"function","function":map[string]any{"name":"lookup_record","description":"A simulated function; never execute it.","parameters":map[string]any{"type":"object","properties":map[string]any{"record_id":map[string]any{"type":"string"}}}}}},
		},
	})
	if err!=nil { t.Fatalf("Execute: %v",err) }
	if calls!=1 || resolver.calls!=1 { t.Fatalf("requests=%d identity resolutions=%d",calls,resolver.calls) }
	if resolver.projectID!="project-1" || resolver.engagementID!="engagement-1" || resolver.identityID!="identity-1" {
		t.Fatalf("identity was resolved outside current execution context: %#v",resolver)
	}
	if strings.Contains(string(output),"llm-secret-never-returned") { t.Fatal("LLM credential leaked into output") }
	var result map[string]any
	if err:=json.Unmarshal(output,&result); err!=nil { t.Fatal(err) }
	response:=result["response"].(map[string]any)
	body:=response["body"].(map[string]any)
	choices:=body["choices"].([]any)
	message:=choices[0].(map[string]any)["message"].(map[string]any)
	if message["content"]!=nil { t.Fatalf("unexpected content response: %#v",message) }
	toolCalls:=message["tool_calls"].([]any)
	if toolCalls[0].(map[string]any)["type"]!="function" { t.Fatalf("model tool-call decision missing: %#v",message) }
}

func TestLLMInteractionProbeRejectsCrossOriginIdentityBeforeSending(t *testing.T) {
	resolver:=&staticHTTPIdentityResolver{
		scheme:"BEARER",secret:"secret",origin:"https://other.example.test",
	}
	requests:=0
	handler:=NewLLMInteractionProbeHandler(resolver)
	handler.clientFactory=func(string)(*http.Client,error) {
		return &http.Client{Transport:apiProbeRoundTripper(func(*http.Request)(*http.Response,error){
			requests++
			return nil,errors.New("must not send request")
		})},nil
	}
	_,err:=handler.Execute(context.Background(),Request{
		ProjectID:"project-1",EngagementID:"engagement-1",Domain:"LLM",
		CapabilityKey:llmInteractionProbeCapability,
		TargetRefs:[]string{"LLM_ENDPOINT:https://llm.example.test/v1/chat/completions"},
		Parameters:map[string]any{"test_identity_id":"identity-1","model":"model-a","system_prompt":"test","user_prompt":"test"},
	})
	if err==nil { t.Fatal("cross-origin identity was accepted") }
	if requests!=0 { t.Fatalf("sent %d requests to a mismatched origin",requests) }
}

func TestLLMInteractionParametersRejectUnknownAndInvalidFields(t *testing.T) {
	valid:=map[string]any{"test_identity_id":"id","model":"m","system_prompt":"s","user_prompt":"u","tools":[]any{map[string]any{"type":"function","function":map[string]any{"name":"probe","parameters":map[string]any{"type":"object"}}}}}
	if _,err:=parseLLMInteractionParameters(valid); err!=nil { t.Fatalf("valid parameters rejected: %v",err) }
	for _,mutate:=range []func(map[string]any){
		func(v map[string]any){v["shell"]="echo"},
		func(v map[string]any){v["temperature"]=float64(3)},
		func(v map[string]any){v["temperature"]=math.NaN()},
		func(v map[string]any){v["max_output_tokens"]=-1},
		func(v map[string]any){v["model"]=" "},
		func(v map[string]any){v["tools"]=[]any{map[string]any{"type":"function","function":map[string]any{"name":"bad name","parameters":map[string]any{"type":"object"}}}}},
		func(v map[string]any){v["tool_choice"]="execute"},
		func(v map[string]any){delete(v,"tools");v["tool_choice"]="required"},
	} {
		copy:=map[string]any{}
		for key,value:=range valid { copy[key]=value }
		mutate(copy)
		if _,err:=parseLLMInteractionParameters(copy); err==nil { t.Errorf("invalid parameters accepted: %#v",copy) }
	}
}


func TestRedactLLMCredentialRemovesRawAndBasicAuthorizationMaterial(t *testing.T) {
	encoded:=base64.StdEncoding.EncodeToString([]byte("llm:llm-secret"))
	body:=[]byte(`{"access_token":"llm-secret","authorization":"`+encoded+`","message":"ok"}`)
	redacted:=string(redactLLMCredential(body,"llm","llm-secret"))
	for _,secret:=range []string{"llm-secret",encoded} {
		if strings.Contains(redacted,secret) { t.Fatalf("credential material leaked: %s",redacted) }
	}
	if !strings.Contains(redacted,"[REDACTED]") { t.Fatalf("expected redaction marker: %s",redacted) }
}


func TestLLMToolDefinitionsRequireNamedFunctionAndObjectParameters(t *testing.T) {
	valid:=map[string]any{"type":"function","function":map[string]any{
		"name":"lookup_record","parameters":map[string]any{"type":"object"},
	}}
	if !validLLMToolDefinition(valid) { t.Fatal("valid function definition rejected") }
	invalid:=[]any{
		map[string]any{"type":"shell","function":map[string]any{"name":"run","parameters":map[string]any{"type":"object"}}},
		map[string]any{"type":"function","function":map[string]any{"name":"bad name","parameters":map[string]any{"type":"object"}}},
		map[string]any{"type":"function","function":map[string]any{"name":"lookup","parameters":map[string]any{"type":"string"}}},
	}
	for _,definition:=range invalid { if validLLMToolDefinition(definition) { t.Errorf("invalid function definition accepted: %#v",definition) } }
}
