package dockerexec

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRemoveImageRequiresDigestPinnedReference(t *testing.T) {
	engine := newHTTPDockerEngineForTest("http://docker", http.DefaultClient)
	for _, reference := range []string{
		"ubuntu:latest",
		"registry.example/tools/nmap:1.0",
		"registry.example/tools/nmap@sha256:short",
		" registry.example/tools/nmap@sha256:" + strings.Repeat("a", 64),
	} {
		if err := engine.RemoveImage(context.Background(), reference); err == nil {
			t.Fatalf("RemoveImage(%q) unexpectedly succeeded", reference)
		}
	}
}

func TestRemoveImageUsesNonForceDockerDelete(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	reference := "registry.example/tools/nmap@" + digest
	var requestURI string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/version":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"ApiVersion":"1.45"}`)
		case r.Method == http.MethodDelete:
			requestURI = r.URL.RequestURI()
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprint(w, `[{"Untagged":"`+reference+`"}]`)
		default:
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	engine := newHTTPDockerEngineForTest(server.URL, server.Client())
	if err := engine.RemoveImage(context.Background(), reference); err != nil {
		t.Fatalf("RemoveImage() error = %v", err)
	}
	if !strings.Contains(requestURI, "force=false") || !strings.Contains(requestURI, "noprune=false") {
		t.Fatalf("Docker delete request must be non-forcing, got %q", requestURI)
	}
	if !strings.Contains(requestURI, "registry.example") || !strings.Contains(requestURI, "sha256") {
		t.Fatalf("Docker delete request did not identify the pinned image: %q", requestURI)
	}
}

func TestRemoveImageTreatsMissingImageAsAlreadyUninstalled(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	reference := "registry.example/tools/nmap@" + digest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/version" {
			_, _ = fmt.Fprint(w, `{"ApiVersion":"1.45"}`)
			return
		}
		http.Error(w, "image not found", http.StatusNotFound)
	}))
	defer server.Close()

	engine := newHTTPDockerEngineForTest(server.URL, server.Client())
	if err := engine.RemoveImage(context.Background(), reference); err != nil {
		t.Fatalf("RemoveImage() should be idempotent for a missing image: %v", err)
	}
}

func TestInspectImageIsLocalOnlyAndRequiresExactDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	reference := "registry.example/tools/nmap@" + digest
	postCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" { _, _ = fmt.Fprint(w, `{"ApiVersion":"1.45"}`); return }
		if r.Method == http.MethodPost { postCalls++; http.Error(w, "pull must not happen", http.StatusInternalServerError); return }
		if r.Method != http.MethodGet { http.Error(w, "unexpected method", http.StatusMethodNotAllowed); return }
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"Id":"sha256:%s","RepoDigests":[%q]}`, strings.Repeat("d", 64), reference)
	}))
	defer server.Close()
	engine := newHTTPDockerEngineForTest(server.URL, server.Client())
	if err := engine.InspectImage(context.Background(), reference); err != nil { t.Fatalf("InspectImage() error = %v", err) }
	if postCalls != 0 { t.Fatalf("InspectImage attempted %d Docker POST calls; local health checks must never pull", postCalls) }
	if err := engine.InspectImage(context.Background(), "registry.example/tools/nmap:latest"); err == nil { t.Fatal("mutable image reference was accepted") }
}
