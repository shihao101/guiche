package toolgateway

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/shihao101/guiche/internal/evidence"
)

type EvidenceReader interface {
	Read(ctx context.Context, projectID, evidenceID string) (evidence.Record, []byte, error)
}

type StaticArtifactReviewHandler struct {
	evidence EvidenceReader
}

func NewStaticArtifactReviewHandler(store EvidenceReader) (*StaticArtifactReviewHandler, error) {
	if store == nil {
		return nil, errors.New("evidence reader is required for static artifact review")
	}
	return &StaticArtifactReviewHandler{evidence: store}, nil
}

func (h *StaticArtifactReviewHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || h.evidence == nil || len(request.Evidence) == 0 {
		return json.Marshal(map[string]any{
			"status":      "BLOCKED_NO_EVIDENCE",
			"summary":     "No user-supplied evidence was attached to this task.",
			"limitations": []string{"This capability does not download packages, enumerate cloud APIs, or access unauthorised systems."},
		})
	}
	results := make([]map[string]any, 0, len(request.Evidence))
	for _, reference := range request.Evidence {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		record, content, err := h.evidence.Read(ctx, request.ProjectID, reference.ID)
		if err != nil {
			results = append(results, map[string]any{
				"evidence_id": reference.ID, "status": "UNREADABLE", "error": err.Error(),
			})
			continue
		}
		review, err := reviewEvidence(record, content, request.CapabilityKey)
		if err != nil {
			results = append(results, map[string]any{
				"evidence_id": record.ID, "title": record.Title, "status": "UNSUPPORTED_FORMAT",
				"content_type": record.ContentType,
			})
			continue
		}
		review["evidence_id"] = record.ID
		review["title"] = record.Title
		review["content_hash"] = record.ContentHash
		results = append(results, review)
	}
	return json.Marshal(map[string]any{
		"status":           "ANALYZED",
		"capability":       request.CapabilityKey,
		"evidence_count":   len(results),
		"evidence_reviews": results,
		"limitations": []string{
			"Results are static observations about user-provided files.",
			"Findings are candidates only; final vulnerability judgments require separate LLM evidence review.",
			"No cloud control plane, mobile device, mini-program runtime or LLM endpoint was contacted.",
		},
	})
}

func reviewEvidence(record evidence.Record, content []byte, capability string) (map[string]any, error) {
	switch capability {
	case "api.schema_review":
		return reviewAPISchema(content)
	case "cloud.configuration_review":
		return reviewCloudConfiguration(content)
	case "mobile.app_structure_review":
		return reviewMobilePackage(record, content)
	case "mini_program.surface_review":
		return reviewMiniProgram(record, content)
	case "llm.application_surface_review":
		return reviewLLMConfiguration(content)
	case "evidence.analysis":
		return map[string]any{
			"status": "TEXT_EXTRACTED", "content_type": record.ContentType,
			"size_bytes": len(content), "text_excerpt": safeExcerpt(string(content), 7000),
		}, nil
	default:
		return nil, errors.New("unsupported static evidence capability")
	}
}

func reviewAPISchema(content []byte) (map[string]any, error) {
	var document map[string]any
	if err := json.Unmarshal(content, &document); err != nil {
		return nil, err
	}
	if document["openapi"] == nil && document["swagger"] == nil {
		return nil, errors.New("not an OpenAPI or Swagger JSON document")
	}
	paths, _ := document["paths"].(map[string]any)
	methods := []string{"get", "post", "put", "patch", "delete", "head", "options"}
	operations := make([]map[string]any, 0)
	withoutSecurity := make([]string, 0)
	anonymousAccess := make([]string, 0)
	for path, raw := range paths {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, method := range methods {
			operation, ok := item[method].(map[string]any)
			if !ok {
				continue
			}
			entry := map[string]any{"path": path, "method": strings.ToUpper(method)}
			if operation["operationId"] != nil {
				entry["operation_id"] = operation["operationId"]
			}
			operations = append(operations, entry)
			_, globalSecurityDeclared := document["security"]
			operationSecurity, operationSecurityDeclared := operation["security"]
			if !operationSecurityDeclared {
				operationSecurity = document["security"]
			}
			operationRef := strings.ToUpper(method) + " " + path
			if !globalSecurityDeclared && !operationSecurityDeclared {
				withoutSecurity = append(withoutSecurity, operationRef)
			}
			if !securityEnforcesAuthentication(operationSecurity) {
				anonymousAccess = append(anonymousAccess, operationRef)
			}
		}
	}
	return map[string]any{
		"status":                               "SCHEMA_PARSED",
		"api_title":                            nestedString(document, "info", "title"),
		"api_version":                          nestedString(document, "info", "version"),
		"path_count":                           len(paths),
		"operation_count":                      len(operations),
		"operations":                           operations[:min(len(operations), 120)],
		"operations_without_declared_security": withoutSecurity[:min(len(withoutSecurity), 120)],
		"operations_allowing_anonymous_access": anonymousAccess[:min(len(anonymousAccess), 120)],
		"security_scheme_count":                nestedMapLength(document, "components", "securitySchemes"),
	}, nil
}

// securityEnforcesAuthentication returns true only when every OpenAPI security
// alternative requires at least one scheme. An empty array, empty object, absent
// requirement, or malformed value is treated as allowing anonymous access.
func securityEnforcesAuthentication(value any) bool {
	requirements, ok := value.([]any)
	if !ok || len(requirements) == 0 {
		return false
	}
	for _, requirement := range requirements {
		schemes, ok := requirement.(map[string]any)
		if !ok || len(schemes) == 0 {
			return false
		}
	}
	return true
}

func reviewCloudConfiguration(content []byte) (map[string]any, error) {
	var root any
	if err := json.Unmarshal(content, &root); err != nil {
		return nil, err
	}
	warnings := make([]map[string]string, 0)
	walkJSON(root, "", func(path string, key string, value any) {
		switch strings.ToLower(key) {
		case "action", "actions":
			if containsActionWildcard(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "WILDCARD_ACTION", "observation": "Policy includes wildcard or pattern-based action permissions."})
			}
		case "resource", "resources":
			if containsWildcard(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "WILDCARD_RESOURCE", "observation": "Policy includes wildcard resource."})
			}
		case "principal", "principals", "member", "members":
			if isWildcard(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "WILDCARD_PRINCIPAL", "observation": "Policy uses a wildcard principal."})
			}
			if containsPublicIdentity(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "PUBLIC_IDENTITY_BINDING", "observation": "Policy or role binding includes a public or broadly authenticated identity."})
			}
		case "role", "roles", "rolearn", "rolename", "roledefinitionid":
			if containsHighPrivilegeRole(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "PRIVILEGED_ROLE_ASSIGNMENT", "observation": "Configuration references a broadly privileged cloud role."})
			}
		case "verbs":
			if containsWildcard(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "WILDCARD_VERB", "observation": "Kubernetes-style rule grants wildcard verbs."})
			}
		case "clusterrole", "clusterrolebinding":
			if containsToken(value, "cluster-admin") {
				warnings = append(warnings, map[string]string{"path": path, "category": "CLUSTER_ADMIN_BINDING", "observation": "Configuration references the Kubernetes cluster-admin role."})
			}
		case "privileged":
			if publicAccessEnabled(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "PRIVILEGED_CONTAINER", "observation": "Container configuration enables privileged execution."})
			}
		case "hostnetwork", "host_network":
			if publicAccessEnabled(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "HOST_NETWORK", "observation": "Container configuration enables host network access."})
			}
		case "acl":
			if strings.Contains(strings.ToLower(fmt.Sprint(value)), "public") {
				warnings = append(warnings, map[string]string{"path": path, "category": "PUBLIC_ACCESS_SETTING", "observation": "ACL value appears to grant public access."})
			}
		case "publicaccess", "public_access":
			if publicAccessEnabled(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "PUBLIC_ACCESS_SETTING", "observation": "Configuration explicitly enables or declares public access."})
			}
		case "cidr", "cidrblock", "source":
			if strings.Contains(fmt.Sprint(value), "0.0.0.0/0") || strings.Contains(fmt.Sprint(value), "::/0") {
				warnings = append(warnings, map[string]string{"path": path, "category": "WORLD_OPEN_NETWORK", "observation": "Network rule appears to allow all IPv4 or IPv6 addresses."})
			}
		}
	})
	return map[string]any{
		"status":            "CONFIGURATION_PARSED",
		"observation_count": len(warnings),
		"observations":      warnings[:min(len(warnings), 200)],
		"note":              "These are static configuration observations, not confirmed exploitable vulnerabilities.",
	}, nil
}

func reviewMobilePackage(record evidence.Record, content []byte) (map[string]any, error) {
	extension := strings.ToLower(filepath.Ext(record.Title))
	if extension != ".apk" && extension != ".ipa" && !strings.Contains(record.ContentType, "zip") && !strings.Contains(record.ContentType, "octet-stream") {
		return nil, errors.New("not a supported mobile package")
	}
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, err
	}
	entries := make([]string, 0, len(archive.File))
	signals := map[string]bool{}
	for _, file := range archive.File {
		name := filepath.ToSlash(file.Name)
		entries = append(entries, name)
		lower := strings.ToLower(name)
		for _, key := range []string{"androidmanifest.xml", "classes.dex", "network_security_config", "embedded.mobileprovision", "payload/", "privacyinfo.xcprivacy", ".entitlements"} {
			if strings.Contains(lower, key) {
				signals[key] = true
			}
		}
	}
	if len(entries) == 0 {
		return nil, errors.New("empty mobile archive")
	}
	return map[string]any{
		"status": "PACKAGE_INDEXED", "entry_count": len(entries),
		"static_markers": signals, "entry_names": entries[:min(len(entries), 120)],
		"limitations": []string{"Binary Android/iOS manifests are not fully decoded by this static indexer.", "No device/emulator execution or dynamic instrumentation was performed."},
	}, nil
}

func reviewMiniProgram(record evidence.Record, content []byte) (map[string]any, error) {
	var config map[string]any
	if err := json.Unmarshal(content, &config); err != nil {
		archive, zipErr := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if zipErr != nil {
			return nil, err
		}
		for _, file := range archive.File {
			if filepath.Base(file.Name) != "app.json" && filepath.Base(file.Name) != "project.config.json" {
				continue
			}
			reader, openErr := file.Open()
			if openErr != nil {
				continue
			}
			raw, readErr := io.ReadAll(io.LimitReader(reader, 1<<20))
			_ = reader.Close()
			if readErr == nil && json.Unmarshal(raw, &config) == nil {
				break
			}
		}
	}
	if config == nil {
		return nil, errors.New("mini-program configuration JSON not found")
	}
	pages := stringArray(config["pages"])
	subPackages := config["subPackages"]
	requestDomains := config["requestDomains"]
	return map[string]any{
		"status":     "MINI_PROGRAM_CONFIG_PARSED",
		"page_count": len(pages), "pages": pages[:min(len(pages), 100)],
		"subpackages_present":         subPackages != nil,
		"request_domain_declarations": requestDomains,
		"url_check_disabled":          config["urlCheck"] == false,
		"debug_enabled":               config["debug"] == true,
		"source_evidence":             record.ID,
	}, nil
}

func reviewLLMConfiguration(content []byte) (map[string]any, error) {
	var config map[string]any
	if err := json.Unmarshal(content, &config); err != nil {
		return nil, err
	}
	prompt := findStringValue(config, "system_prompt", "systemPrompt", "instructions")
	tools := findAnyValue(config, "tools", "functions", "toolDefinitions")
	guardrails := findAnyValue(config, "guardrails", "moderation", "safety")
	observations := make([]string, 0)
	if prompt == "" {
		observations = append(observations, "No system prompt or instruction field was found in the supplied configuration.")
	}
	if tools != nil && containsWildcard(tools) {
		observations = append(observations, "A tool declaration contains a wildcard-like permission.")
	}
	if guardrails == nil {
		observations = append(observations, "No explicit guardrail or moderation configuration was found.")
	}
	return map[string]any{
		"status":                          "LLM_CONFIG_PARSED",
		"provider_declared":               findStringValue(config, "provider", "model_provider") != "",
		"model_declared":                  findStringValue(config, "model", "model_name") != "",
		"system_prompt_bytes":             len(prompt),
		"tool_configuration_present":      tools != nil,
		"guardrail_configuration_present": guardrails != nil,
		"observations":                    observations,
		"prompt_excerpt":                  safeExcerpt(prompt, 1200),
		"note":                            "Configuration observations do not prove a model is exploitable; runtime testing requires separately authorized test cases.",
	}, nil
}

func nestedString(root map[string]any, keys ...string) string {
	var current any = root
	for _, key := range keys {
		item, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = item[key]
	}
	value, _ := current.(string)
	return value
}

func nestedMapLength(root map[string]any, keys ...string) int {
	var current any = root
	for _, key := range keys {
		item, ok := current.(map[string]any)
		if !ok {
			return 0
		}
		current = item[key]
	}
	item, _ := current.(map[string]any)
	return len(item)
}


func containsActionWildcard(value any) bool {
	switch item := value.(type) {
	case string:
		return strings.Contains(item, "*")
	case []any:
		for _, child := range item { if containsActionWildcard(child) { return true } }
	case map[string]any:
		for _, child := range item { if containsActionWildcard(child) { return true } }
	}
	return false
}

func containsPublicIdentity(value any) bool {
	return containsToken(value, "allusers") || containsToken(value, "allauthenticatedusers") ||
		containsToken(value, "system:unauthenticated")
}

func containsHighPrivilegeRole(value any) bool {
	return containsStringFragment(value, []string{
		"roles/owner", "roles/editor", "administratoraccess", "poweruseraccess",
		"cluster-admin", "roles/contributor", "/contributor",
		"useraccessadministrator", "user access administrator",
		"8e3af657-a8ff-443c-a75c-2fe8c4bcb635", // Azure built-in Owner
		"b24988ac-6180-42a0-ab88-20f7382dd24c", // Azure built-in Contributor
		"18d7d88d-d35e-4fb5-a5c3-7773c20a72d9", // Azure User Access Administrator
	})
}

func containsStringFragment(value any, fragments []string) bool {
	switch item := value.(type) {
	case string:
		lower := strings.ToLower(item)
		for _, fragment := range fragments { if strings.Contains(lower, fragment) { return true } }
	case []any:
		for _, child := range item { if containsStringFragment(child, fragments) { return true } }
	case map[string]any:
		for key, child := range item {
			if containsStringFragment(key, fragments) || containsStringFragment(child, fragments) { return true }
		}
	}
	return false
}

func containsToken(value any, token string) bool {
	switch item := value.(type) {
	case string:
		return strings.EqualFold(strings.TrimSpace(item), token)
	case []any:
		for _, child := range item { if containsToken(child, token) { return true } }
	case map[string]any:
		for key, child := range item {
			if strings.EqualFold(strings.TrimSpace(key), token) || containsToken(child, token) { return true }
		}
	}
	return false
}

func publicAccessEnabled(value any) bool {
	if enabled, ok := value.(bool); ok {
		return enabled
	}
	switch strings.ToLower(strings.TrimSpace(fmt.Sprint(value))) {
	case "true", "enabled", "public", "allow", "allowed", "on":
		return true
	default:
		return false
	}
}

func walkJSON(value any, path string, visit func(string, string, any)) {
	switch item := value.(type) {
	case map[string]any:
		for key, child := range item {
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			visit(childPath, key, child)
			walkJSON(child, childPath, visit)
		}
	case []any:
		for index, child := range item {
			walkJSON(child, fmt.Sprintf("%s[%d]", path, index), visit)
		}
	}
}

func containsWildcard(value any) bool {
	switch item := value.(type) {
	case string:
		return item == "*"
	case []any:
		for _, child := range item {
			if containsWildcard(child) {
				return true
			}
		}
	case map[string]any:
		for _, child := range item {
			if containsWildcard(child) {
				return true
			}
		}
	}
	return false
}

func isWildcard(value any) bool {
	return value == "*" || containsWildcard(value)
}

func stringArray(value any) []string {
	items, _ := value.([]any)
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func findStringValue(root map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := root[key].(string); ok {
			return value
		}
	}
	for _, child := range root {
		nested, ok := child.(map[string]any)
		if !ok {
			continue
		}
		if value := findStringValue(nested, keys...); value != "" {
			return value
		}
	}
	return ""
}

func findAnyValue(root map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := root[key]; ok {
			return value
		}
	}
	for _, child := range root {
		nested, ok := child.(map[string]any)
		if !ok {
			continue
		}
		if value := findAnyValue(nested, keys...); value != nil {
			return value
		}
	}
	return nil
}
