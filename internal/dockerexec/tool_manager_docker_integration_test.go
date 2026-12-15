//go:build integration

package dockerexec

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestToolManagerRealDockerLifecycle exercises the production Docker Engine
// HTTP adapter against the daemon supplied by the CI runner. The test image
// is resolved to an immutable repository digest before the test starts.
func TestToolManagerRealDockerLifecycle(t *testing.T) {
	imageReference := strings.TrimSpace(os.Getenv("GQ_DOCKER_TEST_IMAGE"))
	if imageReference == "" {
		t.Skip("GQ_DOCKER_TEST_IMAGE is not configured")
	}
	const socketPath = "/var/run/docker.sock"
	if _, err := os.Stat(socketPath); err != nil {
		t.Fatalf("Docker Engine socket is unavailable: %v", err)
	}
	at := strings.LastIndex(imageReference, "@")
	if at < 1 || !strings.HasPrefix(imageReference[at+1:], "sha256:") {
		t.Fatalf("Docker test image must be digest-pinned: %q", imageReference)
	}
	digest := imageReference[at+1:]
	engine, err := NewHTTPDockerEngine(socketPath)
	if err != nil {
		t.Fatalf("create production Docker Engine adapter: %v", err)
	}
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "tool-manager"), []ToolManifest{{
		ToolKey: "integration.docker.lifecycle",
		Version: "1.0.0",
		ImageReference: imageReference,
		ImageDigest: digest,
		HealthcheckCommand: []string{"/bin/true"},
		HealthcheckTimeout: 15 * time.Second,
		MemoryBytes: 134217728,
		NanoCPUs: 250000000,
		PidsLimit: 32,
		OutputLimit: 4096,
	}})
	if err != nil {
		t.Fatalf("create Tool Manager: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	installed := false
	defer func() {
		if installed {
			_ = manager.Uninstall(context.Background(), "integration.docker.lifecycle", "1.0.0")
		}
	}()
	result, err := manager.Install(ctx, "integration.docker.lifecycle", "1.0.0")
	if err != nil {
		t.Fatalf("real Docker image verification and isolated healthcheck: %v", err)
	}
	if !result.ImageVerified || !result.Healthy || result.ImageDigest != digest || result.CompletedAt.IsZero() {
		t.Fatalf("real Docker lifecycle returned incomplete evidence: %+v", result)
	}
	installed = true
	if err := manager.Uninstall(ctx, "integration.docker.lifecycle", "1.0.0"); err != nil {
		t.Fatalf("real Docker digest-pinned image removal: %v", err)
	}
	installed = false
}
