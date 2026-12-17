package dockerexec

import (
	"errors"
	"strings"
)

const (
	BuiltinKaliToolKey      = "builtin.kali.nmap_tcp_fingerprint"
	BuiltinKaliUDPToolKey  = "builtin.kali.nmap_udp_service_fingerprint"
	BuiltinKaliToolVersion = "1.0.0"
	BuiltinKaliImageDigest  = "sha256:c63d9f4a94a270281234ef736c05fe6eb01190d91ecb452fd6c28823c8168142"
)

// ToolDeploymentPolicy is the API-visible portion of a reviewed source-controlled
// Tool Manifest. It contains no registry path or executable command.
type ToolDeploymentPolicy struct {
	ToolKey string
	Version string
	ImageDigest string
	SharedRuntimeImage bool
}

// BuiltinToolDeploymentPolicies is the immutable allowlist shared by API and Executor.
func BuiltinToolDeploymentPolicies() []ToolDeploymentPolicy {
	return []ToolDeploymentPolicy{
		{ToolKey: BuiltinKaliToolKey, Version: BuiltinKaliToolVersion, ImageDigest: BuiltinKaliImageDigest, SharedRuntimeImage: true},
		{ToolKey: BuiltinKaliUDPToolKey, Version: BuiltinKaliToolVersion, ImageDigest: BuiltinKaliImageDigest, SharedRuntimeImage: true},
	}
}

// BuiltinToolManifests returns the reviewed, source-controlled Tool catalog.
// The configured registry/repository may vary, but the immutable digest and
// executable contract are fixed by the shipped database Tool Version.
func BuiltinToolManifests(kaliImageReference string) ([]ToolManifest, error) {
	imageReference := strings.TrimSpace(kaliImageReference)
	if imageReference == "" || imageReference != kaliImageReference ||
		!strings.HasSuffix(imageReference, "@"+BuiltinKaliImageDigest) {
		return nil, errors.New("GQ_KALI_IMAGE must reference the built-in Tool Version digest")
	}
	manifest := ToolManifest{
		Version: BuiltinKaliToolVersion,
		ImageReference: imageReference,
		ImageDigest: BuiltinKaliImageDigest,
		SharedRuntimeImage: true,
		HealthcheckCommand: []string{"nmap", "--version"},
		HealthcheckTimeout: 0,
		MemoryBytes: 0,
		NanoCPUs: 0,
		PidsLimit: 0,
		OutputLimit: 0,
	}
	tcp := manifest
	tcp.ToolKey = BuiltinKaliToolKey
	udp := manifest
	udp.ToolKey = BuiltinKaliUDPToolKey
	return []ToolManifest{tcp, udp}, nil
}
