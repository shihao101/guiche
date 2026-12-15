package dockerexec

import (
	"errors"
	"strings"
	"time"
)

const (
	builtinKaliToolKey      = "builtin.kali.nmap_tcp_fingerprint"
	builtinKaliToolVersion  = "1.0.0"
	builtinKaliImageDigest  = "sha256:c63d9f4a94a270281234ef736c05fe6eb01190d91ecb452fd6c28823c8168142"
)

// BuiltinToolManifests returns the reviewed, source-controlled Tool catalog.
// The configured registry/repository may vary, but the immutable digest and
// executable contract are fixed by the shipped database Tool Version.
func BuiltinToolManifests(kaliImageReference string) ([]ToolManifest, error) {
	imageReference := strings.TrimSpace(kaliImageReference)
	if imageReference == "" || imageReference != kaliImageReference ||
		!strings.HasSuffix(imageReference, "@"+builtinKaliImageDigest) {
		return nil, errors.New("GQ_KALI_IMAGE must reference the built-in Tool Version digest")
	}
	return []ToolManifest{{
		ToolKey: builtinKaliToolKey,
		Version: builtinKaliToolVersion,
		ImageReference: imageReference,
		ImageDigest: builtinKaliImageDigest,
		SharedRuntimeImage: true,
		HealthcheckCommand: []string{"nmap", "--version"},
		HealthcheckTimeout: 20 * time.Second,
		MemoryBytes: 1073741824,
		NanoCPUs: 1000000000,
		PidsLimit: 256,
		OutputLimit: 262144,
	}}, nil
}
