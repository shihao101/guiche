package dockerexec

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeLifecycleEngine struct {
	fakeEngine
	removedImage string
	inspectedImage string
	inspectErr error
	removeErr error
}

func (f *fakeLifecycleEngine) InspectImage(_ context.Context, reference string) error {
	f.inspectedImage = reference
	return f.inspectErr
}

func (f *fakeLifecycleEngine) RemoveImage(_ context.Context, reference string) error {
	f.removedImage = reference
	return f.removeErr
}

func testToolManifest() ToolManifest {
	digest := "sha256:" + strings.Repeat("a", 64)
	return ToolManifest{
		ToolKey: "builtin.test.nmap", Version: "1.2.3",
		ImageReference: "registry.example/tools/nmap@" + digest, ImageDigest: digest,
		HealthcheckCommand: []string{"nmap", "--version"},
		HealthcheckTimeout: 10 * time.Second, MemoryBytes: 268435456,
		NanoCPUs: 500000000, PidsLimit: 64, OutputLimit: 16384,
	}
}

func TestToolManagerInstallVerifiesImageAndRunsManifestHealthcheck(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	engine.waitCode = 0
	engine.stdout = []byte("Nmap version 7.95")
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "tool-work"), []ToolManifest{testToolManifest()})
	if err != nil {
		t.Fatalf("NewToolManager() error = %v", err)
	}
	result, err := manager.Install(context.Background(), "builtin.test.nmap", "1.2.3")
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if !engine.imageEnsured || engine.created == nil || engine.startedID == "" || engine.removedID == "" {
		t.Fatalf("install did not ensure image, run healthcheck, and clean up container: %#v", engine)
	}
	if strings.Join(engine.created.Command, " ") != "nmap --version" || engine.created.Network != "none" {
		t.Fatalf("healthcheck did not use the manifest command in an isolated network namespace: %#v", engine.created)
	}
	if !result.ImageVerified || !result.Healthy || !strings.Contains(result.HealthOutput, "Nmap version") {
		t.Fatalf("unexpected deployment result: %#v", result)
	}
}

func TestToolManagerRejectsUnregisteredToolAndMutableManifest(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	manifest := testToolManifest()
	if _, err := NewToolManager(engine, filepath.Join(t.TempDir(), "work"), []ToolManifest{manifest, manifest}); err == nil {
		t.Fatal("duplicate manifest unexpectedly accepted")
	}
	manifest.ImageReference = "registry.example/tools/nmap:latest"
	if _, err := NewToolManager(engine, filepath.Join(t.TempDir(), "work"), []ToolManifest{manifest}); err == nil {
		t.Fatal("mutable image tag unexpectedly accepted")
	}
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "work2"), []ToolManifest{testToolManifest()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Install(context.Background(), "builtin.unknown.tool", "1.0.0"); !errors.Is(err, ErrInvalidExecution) {
		t.Fatalf("unknown Tool error = %v, want ErrInvalidExecution", err)
	}
}

func TestToolManagerRejectsShellHealthcheck(t *testing.T) {
	manifest := testToolManifest()
	manifest.HealthcheckCommand = []string{"/bin/sh", "-c", "nmap --version"}
	if _, err := NewToolManager(&fakeLifecycleEngine{}, filepath.Join(t.TempDir(), "work"), []ToolManifest{manifest}); err == nil {
		t.Fatal("shell-based healthcheck unexpectedly accepted")
	}
}

func TestToolManagerUninstallUsesOnlyManifestImage(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "work"), []ToolManifest{testToolManifest()})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Uninstall(context.Background(), "builtin.test.nmap", "1.2.3"); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if engine.removedImage != testToolManifest().ImageReference {
		t.Fatalf("removed image = %q, want manifest image %q", engine.removedImage, testToolManifest().ImageReference)
	}
	engine.removeErr = errors.New("image is still referenced")
	if err := manager.Uninstall(context.Background(), "builtin.test.nmap", "1.2.3"); err == nil {
		t.Fatal("image removal conflict was ignored")
	}
}

func TestToolManagerFailedHealthcheckIsNotReportedHealthy(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	engine.waitCode = 2
	engine.stdout = []byte("nmap missing dependency")
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "tool-work"), []ToolManifest{testToolManifest()})
	if err != nil {
		t.Fatal(err)
	}
	result, err := manager.Install(context.Background(), "builtin.test.nmap", "1.2.3")
	if err == nil {
		t.Fatal("non-zero healthcheck unexpectedly succeeded")
	}
	if result.Healthy {
		t.Fatal("failed healthcheck was reported healthy")
	}
	if engine.removedID == "" {
		t.Fatal("failed healthcheck container was not cleaned up")
	}
}


func TestToolManagerHealthcheckDoesNotPullOrInstallMissingImages(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	manifest := testToolManifest()
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "tool-work"), []ToolManifest{manifest})
	if err != nil { t.Fatal(err) }
	engine.inspectErr = errors.New("No such image")
	if _, err := manager.Healthcheck(context.Background(), manifest.ToolKey, manifest.Version); err == nil { t.Fatal("Healthcheck unexpectedly succeeded for a missing local image") }
	if engine.inspectedImage != manifest.ImageReference { t.Fatalf("inspected image=%q, want %q", engine.inspectedImage, manifest.ImageReference) }
	if engine.imageEnsured { t.Fatal("Healthcheck called EnsureImage and may have pulled the image") }
	if engine.created != nil { t.Fatal("healthcheck container created without a locally verified image") }
}

func TestToolManagerHealthcheckRunsAfterLocalDigestInspection(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	engine.stdout = []byte("Nmap version 7.95")
	manifest := testToolManifest()
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "tool-work"), []ToolManifest{manifest})
	if err != nil { t.Fatal(err) }
	result, err := manager.Healthcheck(context.Background(), manifest.ToolKey, manifest.Version)
	if err != nil { t.Fatalf("Healthcheck() error = %v", err) }
	if !result.ImageVerified || !result.Healthy || result.ImageDigest != manifest.ImageDigest { t.Fatalf("unexpected result: %#v", result) }
	if engine.inspectedImage != manifest.ImageReference || engine.imageEnsured { t.Fatalf("healthcheck was not local-only: %#v", engine) }
	if engine.created == nil || engine.removedID == "" { t.Fatalf("healthcheck container lifecycle incomplete: %#v", engine) }
}
func TestToolManagerRefusesToRemoveSharedExecutorRuntimeImage(t *testing.T) {
	engine := &fakeLifecycleEngine{}
	manifest := testToolManifest()
	manifest.SharedRuntimeImage = true
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "work"), []ToolManifest{manifest})
	if err != nil {
		t.Fatalf("NewToolManager() error = %v", err)
	}
	if err := manager.Uninstall(context.Background(), manifest.ToolKey, manifest.Version); !errors.Is(err, ErrInvalidExecution) {
		t.Fatalf("Uninstall() error = %v, want ErrInvalidExecution for shared runtime", err)
	}
	if engine.removedImage != "" {
		t.Fatalf("shared runtime image removal was attempted: %q", engine.removedImage)
	}
}


func TestBuiltinToolManifestsRequireTheSeededImmutableDigest(t *testing.T) {
	valid := "registry.example/guiche/kali@" + BuiltinKaliImageDigest
	manifests, err := BuiltinToolManifests(valid)
	if err != nil {
		t.Fatalf("BuiltinToolManifests() error = %v", err)
	}
	if len(manifests) != 2 || manifests[0].ToolKey != BuiltinKaliToolKey ||
		manifests[0].Version != BuiltinKaliToolVersion || !manifests[0].SharedRuntimeImage ||
		manifests[1].ToolKey != BuiltinKaliUDPToolKey || !manifests[1].SharedRuntimeImage ||
		manifests[0].HealthcheckTimeout != 0 || manifests[1].HealthcheckTimeout != 0 {
		t.Fatalf("unexpected built-in Tool manifest: %#v", manifests)
	}
	for _, invalid := range []string{
		"registry.example/guiche/kali:latest",
		"registry.example/guiche/kali@" + "sha256:" + strings.Repeat("b", 64),
		" " + valid,
	} {
		if _, err := BuiltinToolManifests(invalid); err == nil {
			t.Fatalf("BuiltinToolManifests(%q) unexpectedly accepted", invalid)
		}
	}
}


func TestToolManagerResourceBudgetsAreOperatorConfiguredWithoutCodeCeilings(t *testing.T) {
	manifest := testToolManifest()
	manifest.HealthcheckTimeout = 24 * time.Hour
	manifest.MemoryBytes = 1 << 44
	manifest.NanoCPUs = 1 << 42
	manifest.PidsLimit = 1 << 20
	manifest.OutputLimit = 1 << 40
	if _, err := NewToolManager(&fakeLifecycleEngine{}, filepath.Join(t.TempDir(), "large-budget"), []ToolManifest{manifest}); err != nil {
		t.Fatalf("large operator-configured Tool budget was rejected: %v", err)
	}

	manifest.HealthcheckTimeout = 0
	manifest.MemoryBytes = 0
	manifest.NanoCPUs = 0
	manifest.PidsLimit = 0
	manifest.OutputLimit = 0
	if _, err := NewToolManager(&fakeLifecycleEngine{}, filepath.Join(t.TempDir(), "unbounded-resources"), []ToolManifest{manifest}); err != nil {
		t.Fatalf("zero/unbounded optional resource budget was rejected: %v", err)
	}
}

func TestToolManagerUnboundedHealthcheckAndOutputDoNotInventDeadlinesOrCaps(t *testing.T) {
	engine := &fakeLifecycleEngine{stdout: []byte("nmap healthcheck output")}
	manifest := testToolManifest()
	manifest.HealthcheckTimeout = 0
	manifest.OutputLimit = 0
	manager, err := NewToolManager(engine, filepath.Join(t.TempDir(), "unbounded-healthcheck"), []ToolManifest{manifest})
	if err != nil { t.Fatalf("NewToolManager: %v", err) }
	result, err := manager.Healthcheck(context.Background(), manifest.ToolKey, manifest.Version)
	if err != nil { t.Fatalf("unbounded Healthcheck: %v", err) }
	if !result.Healthy || result.HealthOutput != "nmap healthcheck output" { t.Fatalf("unexpected result: %#v", result) }
}
