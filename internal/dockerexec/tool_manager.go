package dockerexec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	toolKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,127}$`)
	toolVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][a-zA-Z0-9.-]+)?$`)
)

// ImageLifecycleEngine is implemented by the isolated Docker adapter. Worker
// processes never receive this interface or access to the Docker socket.
type ImageLifecycleEngine interface {
	Engine
	InspectImage(context.Context, string) error
	RemoveImage(context.Context, string) error
}

// ToolManifest is source-controlled deployment metadata. It is never accepted
// from an Agent, browser request, or database row.
type ToolManifest struct {
	ToolKey             string
	Version             string
	ImageReference      string
	ImageDigest         string
	SharedRuntimeImage  bool
	HealthcheckCommand  []string
	HealthcheckTimeout  time.Duration
	MemoryBytes         int64
	NanoCPUs            int64
	PidsLimit           int64
	OutputLimit         int64
}

type ToolDeploymentResult struct {
	ToolKey       string
	Version       string
	ImageReference string
	ImageDigest   string
	ImageVerified bool
	Healthy       bool
	HealthOutput  string
	CompletedAt   time.Time
}

type ToolManager struct {
	engine   ImageLifecycleEngine
	workRoot string
	catalog  map[string]ToolManifest
}

func NewToolManager(engine ImageLifecycleEngine, workRoot string, manifests []ToolManifest) (*ToolManager, error) {
	if engine == nil || strings.TrimSpace(workRoot) == "" || len(manifests) == 0 {
		return nil, ErrInvalidConfig
	}
	root, err := filepath.Abs(workRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve Tool Manager work root: %w", err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, fmt.Errorf("create Tool Manager work root: %w", err)
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%w: Tool Manager work root must be a real directory", ErrInvalidConfig)
	}
	if err := os.Chmod(root, 0700); err != nil {
		return nil, fmt.Errorf("secure Tool Manager work root: %w", err)
	}
	catalog := make(map[string]ToolManifest, len(manifests))
	for _, manifest := range manifests {
		if err := validateToolManifest(manifest); err != nil {
			return nil, err
		}
		key := manifest.ToolKey + "@" + manifest.Version
		if _, exists := catalog[key]; exists {
			return nil, fmt.Errorf("%w: duplicate Tool Manifest %q", ErrInvalidConfig, key)
		}
		manifest.HealthcheckCommand = append([]string(nil), manifest.HealthcheckCommand...)
		catalog[key] = manifest
	}
	return &ToolManager{engine: engine, workRoot: root, catalog: catalog}, nil
}

func validateToolManifest(manifest ToolManifest) error {
	if !toolKeyPattern.MatchString(manifest.ToolKey) ||
		!toolVersionPattern.MatchString(manifest.Version) ||
		!digestPattern.MatchString(manifest.ImageReference) ||
		!strings.HasSuffix(manifest.ImageReference, "@"+manifest.ImageDigest) ||
		!regexp.MustCompile(`^sha256:[a-fA-F0-9]{64}$`).MatchString(manifest.ImageDigest) ||
		len(manifest.ImageReference) > 512 || len(manifest.HealthcheckCommand) == 0 || len(manifest.HealthcheckCommand) > 16 ||
		manifest.HealthcheckTimeout < time.Second || manifest.HealthcheckTimeout > 2*time.Minute ||
		manifest.MemoryBytes < 134217728 || manifest.MemoryBytes > 4294967296 ||
		manifest.NanoCPUs < 250000000 || manifest.NanoCPUs > 4000000000 ||
		manifest.PidsLimit < 16 || manifest.PidsLimit > 1024 ||
		manifest.OutputLimit < 1024 || manifest.OutputLimit > 1048576 {
		return ErrInvalidConfig
	}
	executable := strings.TrimSpace(manifest.HealthcheckCommand[0])
	if executable == "" || strings.ContainsAny(executable, " \t\r\n;&|<>") {
		return ErrInvalidConfig
	}
	base := filepath.Base(executable)
	switch strings.ToLower(base) {
	case "sh", "bash", "dash", "zsh", "cmd", "powershell", "pwsh":
		return ErrInvalidConfig
	}
	for _, argument := range manifest.HealthcheckCommand[1:] {
		if len(argument) > 256 || strings.ContainsAny(argument, "\x00\r\n") {
			return ErrInvalidConfig
		}
	}
	return nil
}

// Install pulls/verifies the immutable image and runs only the health-check
// argv embedded in the reviewed manifest. It never accepts a shell command.
func (m *ToolManager) Install(ctx context.Context, toolKey, version string) (ToolDeploymentResult, error) {
	manifest, ok := m.lookup(toolKey, version)
	if !ok {
		return ToolDeploymentResult{}, ErrInvalidExecution
	}
	if err := m.engine.EnsureImage(ctx, manifest.ImageReference); err != nil {
		return ToolDeploymentResult{}, fmt.Errorf("prepare digest-pinned Tool image: %w", err)
	}
	result := ToolDeploymentResult{
		ToolKey: toolKey, Version: version, ImageReference: manifest.ImageReference,
		ImageDigest: manifest.ImageDigest, ImageVerified: true,
	}
	output, err := m.runHealthcheck(ctx, manifest)
	if err != nil {
		return result, err
	}
	result.Healthy = true
	result.HealthOutput = output
	result.CompletedAt = time.Now().UTC()
	return result, nil
}

// Healthcheck verifies only an image already present on this daemon and
// runs the reviewed manifest probe. It deliberately never calls EnsureImage,
// so a health request cannot pull or install a missing image.
func (m *ToolManager) Healthcheck(ctx context.Context, toolKey, version string) (ToolDeploymentResult, error) {
	manifest, ok := m.lookup(toolKey, version)
	if !ok { return ToolDeploymentResult{}, ErrInvalidExecution }
	if err := m.engine.InspectImage(ctx, manifest.ImageReference); err != nil {
		return ToolDeploymentResult{}, fmt.Errorf("verify locally installed Tool image: %w", err)
	}
	result := ToolDeploymentResult{ToolKey: toolKey, Version: version, ImageReference: manifest.ImageReference, ImageDigest: manifest.ImageDigest, ImageVerified: true}
	output, err := m.runHealthcheck(ctx, manifest)
	result.HealthOutput = output
	if err != nil { return result, err }
	result.Healthy = true
	result.CompletedAt = time.Now().UTC()
	return result, nil
}
// Uninstall removes only the exact image in the reviewed manifest. Docker is
// asked not to force removal or prune layers shared by other tools.
func (m *ToolManager) Uninstall(ctx context.Context, toolKey, version string) error {
	manifest, ok := m.lookup(toolKey, version)
	if !ok {
		return ErrInvalidExecution
	}
	if manifest.SharedRuntimeImage {
		return fmt.Errorf("%w: Tool image is a shared executor runtime and cannot be uninstalled independently", ErrInvalidExecution)
	}
	if err := m.engine.RemoveImage(ctx, manifest.ImageReference); err != nil {
		return fmt.Errorf("uninstall digest-pinned Tool image: %w", err)
	}
	return nil
}

func (m *ToolManager) lookup(toolKey, version string) (ToolManifest, bool) {
	if m == nil {
		return ToolManifest{}, false
	}
	manifest, ok := m.catalog[toolKey+"@"+version]
	return manifest, ok
}

func (m *ToolManager) runHealthcheck(ctx context.Context, manifest ToolManifest) (string, error) {
	workspace, err := os.MkdirTemp(m.workRoot, "gq-tool-health-")
	if err != nil {
		return "", fmt.Errorf("create Tool health-check workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(workspace) }()
	inputPath, outputPath := filepath.Join(workspace, "input"), filepath.Join(workspace, "output")
	if err := os.Mkdir(inputPath, 0700); err != nil {
		return "", err
	}
	if err := os.Mkdir(outputPath, 0700); err != nil {
		return "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, manifest.HealthcheckTimeout)
	defer cancel()
	containerID, err := m.engine.CreateContainer(runCtx, ContainerCreate{
		Name: filepath.Base(workspace),
		Image: manifest.ImageReference, Command: append([]string(nil), manifest.HealthcheckCommand...),
		Environment: []string{"HOME=/tmp", "TMPDIR=/tmp", "TZ=UTC"},
		Labels: map[string]string{"com.guiche.managed": "true", "com.guiche.lifecycle": "healthcheck",
			"com.guiche.tool_key": manifest.ToolKey, "com.guiche.tool_version": manifest.Version},
		Network: "none", WorkingDirectory: "/tmp", User: "1000:1000",
		MemoryBytes: manifest.MemoryBytes, NanoCPUs: manifest.NanoCPUs, PidsLimit: manifest.PidsLimit,
		InputPath: inputPath, OutputPath: outputPath,
	})
	if err != nil {
		return "", fmt.Errorf("create isolated Tool health-check container: %w", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cleanupCancel()
		_ = m.engine.StopContainer(cleanupCtx, containerID, 5)
		_ = m.engine.RemoveContainer(cleanupCtx, containerID)
	}()
	if err := m.engine.StartContainer(runCtx, containerID); err != nil {
		return "", fmt.Errorf("start Tool health-check container: %w", err)
	}
	exitCode, err := m.engine.WaitContainer(runCtx, containerID)
	if err != nil {
		return "", fmt.Errorf("wait for Tool health check: %w", err)
	}
	stdout, stderr, err := m.engine.ContainerLogs(runCtx, containerID, manifest.OutputLimit)
	if err != nil {
		return "", fmt.Errorf("collect Tool health-check output: %w", err)
	}
	if int64(len(stdout)+len(stderr)) > manifest.OutputLimit {
		return "", ErrOutputLimit
	}
	output := string(stdout)
	if len(stderr) > 0 {
		output += "\n" + string(stderr)
	}
	if exitCode != 0 {
		return output, fmt.Errorf("Tool health check exited with status %d", exitCode)
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return output, context.DeadlineExceeded
	}
	return output, nil
}
