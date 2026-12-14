package modelgateway

import "testing"

func TestValidateBaseURLProtocolAndNetworkBoundary(t *testing.T) {
	t.Parallel()
	valid := []struct {
		protocol Protocol
		url      string
	}{
		{ProtocolOpenAICompatible, "https://api.example.com/v1"},
		{ProtocolAnthropic, "https://api.anthropic.com"},
		{ProtocolGemini, "https://generativelanguage.googleapis.com"},
		{ProtocolOllama, "http://127.0.0.1:11434"},
		{ProtocolOllama, "http://localhost:11434"},
	}
	for _, item := range valid {
		if _, err := ValidateBaseURL(item.protocol, item.url); err != nil {
			t.Errorf("%s %q rejected: %v", item.protocol, item.url, err)
		}
	}

	invalid := []struct {
		protocol Protocol
		url      string
	}{
		{ProtocolOpenAICompatible, "http://api.example.com/v1"},
		{ProtocolAnthropic, "http://api.anthropic.com"},
		{ProtocolGemini, "https://127.0.0.1"},
		{ProtocolOpenAICompatible, "https://10.0.0.7/v1"},
		{ProtocolOllama, "http://10.0.0.7:11434"},
		{ProtocolOllama, "http://192.168.1.4:11434"},
		{ProtocolOllama, "http://user:pass@localhost:11434"},
		{ProtocolOllama, "http://localhost:11434?api_key=leak"},
		{Protocol("UNKNOWN"), "https://api.example.com"},
	}
	for _, item := range invalid {
		if _, err := ValidateBaseURL(item.protocol, item.url); err == nil {
			t.Errorf("%s %q unexpectedly accepted", item.protocol, item.url)
		}
	}
}

func TestValidateBaseURLRejectsCredentialEmbeddedInURL(t *testing.T) {
	t.Parallel()
	if _, err := ValidateBaseURL(ProtocolOpenAICompatible, "https://secret@example.com/v1"); err == nil {
		t.Fatal("URL user information must be rejected")
	}
}
