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
	const dockerSocketPath = "/var/run/docker.sock"
	if _, err := os.Stat(dockerSocketPath); err != nil {
		t.Fatalf("Docker Engine socket is unavailable: %v", err)
	}
	at := strings.LastIndex(imageReference, "@")
	if at < 1 || !strings.HasPrefix(imageReference[at+1:], "sha256:") {
		t.Fatalf("Docker test image must be digest-pinned: %q", imageReference)
	}
	digest := imageReference[at+1:]
	engine, err := NewHTTPDockerEngine(dockerSocketPath)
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
	socketPath := filepath.Join(t.TempDir(), "tool-admin.sock")
	serverCtx, stopServer := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	go func() { serverDone <- ServeToolAdminUnixWithGroup(serverCtx, socketPath, manager, -1) }()
	t.Cleanup(func() {
		stopServer()
		select {
		case serverErr := <-serverDone:
			if serverErr != nil {
				t.Errorf("Tool admin socket shutdown: %v", serverErr)
			}
		case <-time.After(5 * time.Second):
			t.Error("Tool admin socket did not stop")
		}
	})
	waitForToolAdminSocket(t, socketPath)
	adminClient, err := NewUnixToolAdminClient(socketPath)
	if err != nil {
		t.Fatalf("create Tool admin Unix client: %v", err)
	}
	// Mark cleanup as required before installation starts: a failed pull or
	// healthcheck can still leave the immutable image present on the daemon.
	// RemoveImage is idempotent for an absent image, so cleanup is safe on
	// every failure path and prevents CI runners accumulating partial installs.
	cleanupRequired := true
	defer func() {
		if cleanupRequired {
			if err := manager.Uninstall(context.Background(), "integration.docker.lifecycle", "1.0.0"); err != nil {
				t.Errorf("cleanup digest-pinned Docker test image: %v", err)
			}
		}
	}()
	result, err := adminClient.Install(ctx, "integration.docker.lifecycle", "1.0.0")
	if err != nil {
		t.Fatalf("real Docker image verification and isolated healthcheck: %v", err)
	}
	if !result.ImageVerified || !result.Healthy || result.ImageDigest != digest || result.CompletedAt.IsZero() {
		t.Fatalf("real Docker lifecycle returned incomplete evidence: %+v", result)
	}
	health, err := adminClient.Healthcheck(ctx, "integration.docker.lifecycle", "1.0.0")
	if err != nil { t.Fatalf("real Docker local-only healthcheck through admin IPC: %v", err) }
	if !health.ImageVerified || !health.Healthy || health.ImageDigest != digest { t.Fatalf("real Docker healthcheck returned incomplete evidence: %+v", health) }
	if err := adminClient.Uninstall(ctx, "integration.docker.lifecycle", "1.0.0"); err != nil {
		t.Fatalf("real Docker digest-pinned image removal: %v", err)
	}
	cleanupRequired = false
}
