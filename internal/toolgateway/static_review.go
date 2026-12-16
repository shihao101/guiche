package toolgateway

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/shihao101/guiche/internal/evidence"
	"howett.net/plist"
	"github.com/shogo82148/androidbinary"
)

var miniProgramSourceRules = []struct {
	code, observation string
	pattern *regexp.Regexp
}{
	{
		code: "MINIPROGRAM_DYNAMIC_CODE_EXECUTION",
		observation: "Source contains eval or dynamic Function construction; verify whether untrusted input can reach this execution sink.",
		pattern: regexp.MustCompile(`(?i)\beval\s*\(|\bnew\s+Function\s*\(`),
	},
	{
		code: "MINIPROGRAM_POSSIBLE_HARDCODED_CREDENTIAL",
		observation: "Source contains a credential-like key assigned a string literal. The value is deliberately withheld; verify secret management and rotation.",
		pattern: regexp.MustCompile(`(?i)\b(?:appsecret|api[_-]?key|secret[_-]?key|access[_-]?token|private[_-]?key)\b\s*[:=]\s*["'][^"'\r\n]{8,}["']`),
	},
	{
		code: "MINIPROGRAM_UNSAFE_HTML_SINK",
		observation: "Source assigns to innerHTML or outerHTML; trace the value source and required output encoding.",
		pattern: regexp.MustCompile(`(?i)\b(?:innerHTML|outerHTML)\s*=`),
	},
	{
		code: "MINIPROGRAM_DEBUGGER_STATEMENT",
		observation: "Source contains a debugger statement; verify production build removal.",
		pattern: regexp.MustCompile(`(?i)\bdebugger\s*;?`),
	},
	{
		code: "MINIPROGRAM_PLAINTEXT_HTTP_LITERAL",
		observation: "Source contains an HTTP URL literal; verify whether the endpoint carries sensitive data and can use HTTPS.",
		pattern: regexp.MustCompile(`(?i)https?://[^\s"'<>]+`),
	},
	{
		code: "MINIPROGRAM_WEBVIEW_COMPONENT",
		observation: "WXML source declares a WebView component; review allowed domains, navigation restrictions and message bridging.",
		pattern: regexp.MustCompile(`(?is)<web-view\b`),
	},
	{
		code: "MINIPROGRAM_WX_REQUEST_USAGE",
		observation: "Source invokes wx.request; inventory the destination and authentication requirements using the supplied source and project configuration.",
		pattern: regexp.MustCompile(`(?i)\bwx\s*\.\s*request\s*\(`),
	},
}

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
			"size_bytes": len(content), "text_excerpt": string(content),
		}, nil
	default:
		return nil, errors.New("unsupported static evidence capability")
	}
}

func reviewAPISchema(content []byte) (map[string]any, error) {
	if len(content) == 0 {
		return nil, errors.New("OpenAPI or Swagger document is empty or exceeds the 5 MiB limit")
	}
	document, err := decodeAPISchemaDocument(content)
	if err != nil {
		return nil, err
	}
	paths, _ := document["paths"].(map[string]any)
	methods := []string{"get", "post", "put", "patch", "delete", "head", "options"}
	operations := make([]map[string]any, 0)
	withoutSecurity := make([]string, 0)
	anonymousAccess := make([]string, 0)
	securityObservations := make([]map[string]string, 0)
	securitySchemes, _ := nestedMap(document, "components", "securitySchemes")
	if len(securitySchemes) == 0 {
		securitySchemes, _ = document["securityDefinitions"].(map[string]any)
	}
	addSecurityObservation := func(code, path, observation string) {
		securityObservations = append(securityObservations, map[string]string{
			"code": code, "path": path, "observation": observation,
		})
	}
	schemeNames := make([]string, 0, len(securitySchemes))
	for name := range securitySchemes { schemeNames = append(schemeNames, name) }
	sort.Strings(schemeNames)
	for _, name := range schemeNames {
		raw := securitySchemes[name]
		scheme, ok := raw.(map[string]any)
		if !ok { continue }
		schemeType := strings.ToLower(fmt.Sprint(scheme["type"]))
		schemeName := strings.ToLower(fmt.Sprint(scheme["scheme"]))
		location := strings.ToLower(fmt.Sprint(scheme["in"]))
		flow := strings.ToLower(fmt.Sprint(scheme["flow"]))
		if schemeType == "apikey" && location == "query" {
			addSecurityObservation("API_KEY_IN_QUERY_STRING", "securitySchemes."+name, "API key authentication places credentials in the URL query string; review URL logging, browser history and referrer exposure.")
		}
		if schemeType == "http" && schemeName == "basic" {
			addSecurityObservation("HTTP_BASIC_AUTH_SCHEME", "securitySchemes."+name, "The API schema declares HTTP Basic authentication; ensure it is only used over TLS and evaluate stronger alternatives.")
		}
		if schemeType == "oauth2" {
			if flow == "implicit" {
				addSecurityObservation("OAUTH_IMPLICIT_GRANT", "securitySchemes."+name, "The Swagger 2 schema declares the OAuth implicit grant, which is deprecated for modern clients.")
			}
			flows, _ := scheme["flows"].(map[string]any)
			for _, flowName := range []string{"implicit", "password"} {
				if _, exists := flows[flowName]; exists {
					code := "OAUTH_IMPLICIT_GRANT"
					if flowName == "password" { code = "OAUTH_PASSWORD_GRANT" }
					addSecurityObservation(code, "securitySchemes."+name+".flows."+flowName, "The OpenAPI OAuth configuration declares a legacy or high-risk OAuth grant; review current OAuth security guidance and client requirements.")
				}
			}
		}
	}
	checkSecurityReferences := func(value any, location string) {
		requirements, ok := value.([]any)
		if !ok { return }
		for requirementIndex, raw := range requirements {
			requirement, ok := raw.(map[string]any)
			if !ok { continue }
			schemeNames := make([]string, 0, len(requirement))
			for schemeName := range requirement { schemeNames = append(schemeNames, schemeName) }
			sort.Strings(schemeNames)
			for _, schemeName := range schemeNames {
				if _, exists := securitySchemes[schemeName]; !exists {
					addSecurityObservation("SECURITY_SCHEME_REFERENCE_UNDEFINED",
						fmt.Sprintf("%s[%d].%s", location, requirementIndex, schemeName),
						"Security requirement references a scheme that is not declared in the document.")
				}
			}
		}
	}
	if globalSecurity, exists := document["security"]; exists {
		checkSecurityReferences(globalSecurity, "security")
	}
	pathNames := make([]string, 0, len(paths))
	for path := range paths { pathNames = append(pathNames, path) }
	sort.Strings(pathNames)
	for _, path := range pathNames {
		raw := paths[path]
		item, ok := raw.(map[string]any)
		if !ok { continue }
		for _, method := range methods {
			operation, ok := item[method].(map[string]any)
			if !ok { continue }
			entry := map[string]any{"path": path, "method": strings.ToUpper(method)}
			if operation["operationId"] != nil { entry["operation_id"] = operation["operationId"] }
			operations = append(operations, entry)
			_, globalSecurityDeclared := document["security"]
			operationSecurity, operationSecurityDeclared := operation["security"]
			if !operationSecurityDeclared { operationSecurity = document["security"] }
			operationRef := strings.ToUpper(method) + " " + path
			if !globalSecurityDeclared && !operationSecurityDeclared { withoutSecurity = append(withoutSecurity, operationRef) }
			if !securityEnforcesAuthentication(operationSecurity) { anonymousAccess = append(anonymousAccess, operationRef) }
			if operationSecurityDeclared { checkSecurityReferences(operationSecurity, "paths."+path+"."+method+".security") }
		}
	}
	servers, _ := document["servers"].([]any)
	for index, raw := range servers {
		server, ok := raw.(map[string]any)
		if !ok { continue }
		serverURL, _ := server["url"].(string)
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(serverURL)), "http://") {
			addSecurityObservation("INSECURE_HTTP_SERVER_URL", fmt.Sprintf("servers[%d].url", index), "The OpenAPI server URL uses plaintext HTTP; verify whether this is a deliberate local/test endpoint.")
		}
	}
	if schemes, ok := document["schemes"].([]any); ok {
		for _, raw := range schemes {
			if strings.EqualFold(fmt.Sprint(raw), "http") {
				addSecurityObservation("INSECURE_HTTP_SERVER_SCHEME", "schemes", "The Swagger 2 document declares HTTP as an available transport scheme.")
				break
			}
		}
	}
	return map[string]any{
		"status": "SCHEMA_PARSED",
		"api_title": nestedString(document, "info", "title"),
		"api_version": nestedString(document, "info", "version"),
		"path_count": len(paths),
		"operation_count": len(operations),
		"operations": operations,
		"operations_without_declared_security": withoutSecurity,
		"operations_allowing_anonymous_access": anonymousAccess,
		"security_scheme_count": len(securitySchemes),
		"security_observation_count": len(securityObservations),
		"security_observations": securityObservations,
	}, nil
}

func decodeAPISchemaDocument(content []byte) (map[string]any, error) {
	var document map[string]any
	if err := json.Unmarshal(content, &document); err == nil {
		if document != nil && (document["openapi"] != nil || document["swagger"] != nil) {
			return document, nil
		}
		return nil, errors.New("not an OpenAPI or Swagger JSON document")
	}
	if err := yaml.Unmarshal(content, &document); err != nil {
		return nil, fmt.Errorf("parse OpenAPI or Swagger JSON/YAML document: %w", err)
	}
	if document == nil || (document["openapi"] == nil && document["swagger"] == nil) {
		return nil, errors.New("not an OpenAPI or Swagger JSON/YAML document")
	}
	return document, nil
}

func nestedMap(root map[string]any, keys ...string) (map[string]any, bool) {
	var current any = root
	for _, key := range keys {
		item, ok := current.(map[string]any)
		if !ok { return nil, false }
		current = item[key]
	}
	result, ok := current.(map[string]any)
	return result, ok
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
	documents, err := decodeStructuredDocuments(content, 0, 0)
	if err != nil { return nil, err }
	warnings := make([]map[string]string, 0)
	walkJSON(documents, "", func(path string, key string, value any) {
		switch strings.ToLower(key) {
		case "action", "actions":
			if containsActionWildcard(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "WILDCARD_ACTION", "observation": "Policy includes wildcard or pattern-based action permissions."})
			}
			if containsStringFragment(value, []string{
				"iam:passrole", "iam:attachuserpolicy", "iam:putuserpolicy",
				"iam:attachrolepolicy", "iam:putrolepolicy", "iam:createpolicyversion",
				"iam:setdefaultpolicyversion",
				"iam:updateassumerolepolicy", "iam:createaccesskey", "iam:createloginprofile",
				"iam:createservicespecificcredential",
				"iam.serviceaccounts.setiampolicy", "iam.serviceaccounts.keys.create",
				"resourcemanager.projects.setiampolicy",
				"microsoft.authorization/roleassignments/write",
				"microsoft.authorization/roledefinitions/write",
				"sts:assumerole",
			}) {
				warnings = append(warnings, map[string]string{"path": path, "category": "CLOUD_IAM_PRIVILEGE_ESCALATION_ACTION", "observation": "IAM policy includes an action commonly used to change identity permissions, create credentials, pass roles or assume another role; trace the effective resource, conditions and trust relationship."})
			}
			if containsStringFragment(value, []string{
				"secretsmanager:getsecretvalue", "ssm:getparameter", "ssm:getparameters",
				"kms:decrypt", "secretmanager.versions.access", "vault.secrets.read",
			}) {
				warnings = append(warnings, map[string]string{"path": path, "category": "CLOUD_SECRET_READ_ACTION", "observation": "IAM policy includes a secret or decryption read action; determine which secrets and key resources are reachable."})
			}
			if containsStringFragment(value, []string{
				"s3:putbucketpolicy", "s3:putbucketacl", "s3:putobjectacl",
				"storage.buckets.setiampolicy", "storage.objects.create",
				"microsoft.storage/storageaccounts/blobservices/containers/write",
			}) {
				warnings = append(warnings, map[string]string{"path": path, "category": "CLOUD_STORAGE_POLICY_OR_WRITE_ACTION", "observation": "IAM policy includes storage policy or write actions; review reachable buckets, containers and public-access controls."})
			}
		case "resource", "resources":
			if containsWildcard(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "WILDCARD_RESOURCE", "observation": "Policy includes wildcard resource."})
			}
		case "name":
			if strings.Contains(strings.ToLower(path), "subjects") && containsPublicIdentity(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "PUBLIC_IDENTITY_BINDING", "observation": "Kubernetes role binding includes a public or unauthenticated subject."})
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
		case "roleref":
			if containsHighPrivilegeRole(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "CLUSTER_ADMIN_BINDING", "observation": "Kubernetes roleRef references the cluster-admin role."})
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
		case "allowprivilegeescalation":
			if publicAccessEnabled(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "PRIVILEGE_ESCALATION_ALLOWED", "observation": "Container configuration allows privilege escalation."})
			}
		case "runasuser":
			if isRootUID(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "CONTAINER_RUNS_AS_ROOT", "observation": "Container securityContext configures UID 0; assess whether root is required."})
			}
		case "hostpath":
			warnings = append(warnings, map[string]string{"path": path, "category": "HOST_PATH_MOUNT", "observation": "Pod configuration mounts a host filesystem path; review host data exposure and mount permissions."})
		case "automountserviceaccounttoken":
			if publicAccessEnabled(value) {
				warnings = append(warnings, map[string]string{"path": path, "category": "SERVICE_ACCOUNT_TOKEN_AUTOMOUNTED", "observation": "Pod configuration explicitly enables ServiceAccount token automounting."})
			}
		case "add":
			if strings.Contains(strings.ToLower(path), "capabilities.add") &&
				containsStringFragment(value, []string{"sys_admin", "net_admin", "sys_ptrace", "dac_override"}) {
				warnings = append(warnings, map[string]string{"path": path, "category": "HIGH_RISK_LINUX_CAPABILITY", "observation": "Container configuration adds a high-risk Linux capability; review least-privilege requirements."})
			}
		case "hostnetwork", "host_network", "hostpid", "hostipc":
			if publicAccessEnabled(value) {
				category := "HOST_NETWORK"
				if strings.Contains(strings.ToLower(key), "pid") { category = "HOST_PID_NAMESPACE" }
				if strings.Contains(strings.ToLower(key), "ipc") { category = "HOST_IPC_NAMESPACE" }
				warnings = append(warnings, map[string]string{"path": path, "category": category, "observation": "Container configuration shares a host namespace."})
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
	sort.Slice(warnings, func(i, j int) bool {
		if warnings[i]["path"] != warnings[j]["path"] { return warnings[i]["path"] < warnings[j]["path"] }
		return warnings[i]["category"] < warnings[j]["category"]
	})
	return map[string]any{
		"status": "CONFIGURATION_PARSED",
		"document_count": len(documents),
		"observation_count": len(warnings),
		"observations": warnings,
		"note": "These are static configuration observations, not confirmed exploitable vulnerabilities.",
	}, nil
}

func decodeStructuredDocuments(content []byte, maxDocuments, maxBytes int) ([]any, error) {
	if len(content) == 0 || (maxBytes > 0 && len(content) > maxBytes) {
		return nil, fmt.Errorf("structured configuration is empty or exceeds the %d byte limit", maxBytes)
	}
	var jsonDocument any
	if json.Unmarshal(content, &jsonDocument) == nil {
		if !isStructuredDocumentRoot(jsonDocument) {
			return nil, errors.New("configuration root must be a JSON object or array")
		}
		return []any{jsonDocument}, nil
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	documents := make([]any, 0, 1)
	for {
		var document any
		err := decoder.Decode(&document)
		if errors.Is(err, io.EOF) { break }
		if err != nil { return nil, fmt.Errorf("parse JSON/YAML configuration: %w", err) }
		if document == nil { continue }
		if !isStructuredDocumentRoot(document) {
			return nil, errors.New("YAML document root must be an object or array")
		}
		documents = append(documents, document)
		if maxDocuments > 0 && len(documents) > maxDocuments {
			return nil, fmt.Errorf("configuration exceeds the %d YAML document limit", maxDocuments)
		}
	}
	if len(documents) == 0 { return nil, errors.New("configuration contains no JSON/YAML documents") }
	return documents, nil
}

func isStructuredDocumentRoot(value any) bool {
	switch value.(type) {
	case map[string]any, []any:
		return true
	default:
		return false
	}
}

func isRootUID(value any) bool {
	switch item := value.(type) {
	case int:
		return item == 0
	case int64:
		return item == 0
	case float64:
		return item == 0
	case string:
		return strings.TrimSpace(item) == "0"
	default:
		return false
	}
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
	entries := make([]string, 0, min(len(archive.File), 2000))
	signals := map[string]bool{}
	securityObservations := make([]map[string]string, 0)
	manifestFormat, iosPlistFormat, networkConfigFormat := "NOT_FOUND", "NOT_FOUND", "NOT_FOUND"
	manifestMetadata := map[string]any{}
	privacyManifestMetadata := map[string]any{"status": "NOT_FOUND"}
	entitlementFilesRead := 0
	metadataEntriesRead, metadataEntriesSkipped := 0, 0
	metadataBytesRead := int64(0)
	readMetadata := func(file *zip.File) ([]byte, error) {
		if file == nil {
			metadataEntriesSkipped++
			return nil, errors.New("mobile metadata entry is unavailable")
		}
		raw, err := readMobileArchiveEntry(file, 0)
		if err != nil {
			metadataEntriesSkipped++
			return nil, err
		}
		metadataEntriesRead++
		metadataBytesRead += int64(len(raw))
		return raw, nil
	}
	for _, file := range archive.File {
		name := filepath.ToSlash(file.Name)
		entries = append(entries, name)
		lower := strings.ToLower(name)
		for _, key := range []string{"androidmanifest.xml", "classes.dex", "network_security_config", "embedded.mobileprovision", "payload/", "privacyinfo.xcprivacy", ".entitlements"} {
			if strings.Contains(lower, key) { signals[key] = true }
		}
		base := strings.ToLower(filepath.Base(name))
		if base == "androidmanifest.xml" || base == "info.plist" || base == "privacyinfo.xcprivacy" {
			raw, readErr := readMetadata(file)
			if readErr == nil {
				switch base {
				case "androidmanifest.xml":
					manifestMetadata = extractAndroidManifestMetadata(raw)
					manifestFormat = "BINARY_OR_UNSUPPORTED"
					if observations, ok := inspectAndroidManifestXML(raw); ok {
						manifestFormat = "XML"
						securityObservations = append(securityObservations, observations...)
					} else if observations, ok := inspectAndroidBinaryManifest(raw); ok {
						manifestFormat = "BINARY_XML"
						securityObservations = append(securityObservations, observations...)
					}
				case "info.plist":
					observations, format, ok := inspectIOSPropertyList(raw, false)
					if ok {
						iosPlistFormat = format
						if manifestFormat == "NOT_FOUND" { manifestFormat = format + "_PLIST" }
						securityObservations = append(securityObservations, observations...)
					}
				case "privacyinfo.xcprivacy":
					var privacyObservations []map[string]string
					var parsedPrivacyManifest bool
					privacyManifestMetadata, privacyObservations, parsedPrivacyManifest = inspectIOSPrivacyManifest(raw)
					if parsedPrivacyManifest {
						securityObservations = append(securityObservations, privacyObservations...)
					}
				}
			}
		}
		if strings.HasSuffix(lower, ".entitlements") || strings.HasSuffix(lower, ".xcent") {
			raw, readErr := readMetadata(file)
			if readErr == nil {
				observations, _, ok := inspectIOSPropertyList(raw, true)
				if ok {
					entitlementFilesRead++
					securityObservations = append(securityObservations, observations...)
				}
			}
		}
		if strings.Contains(lower, "network_security_config") && strings.HasSuffix(lower, ".xml") {
			raw, readErr := readMetadata(file)
			if readErr == nil {
				networkConfigFormat = "BINARY_OR_UNSUPPORTED"
				if observations, ok := inspectAndroidNetworkSecurityConfigXML(raw); ok {
					networkConfigFormat = "XML"
					securityObservations = append(securityObservations, observations...)
				}
			}
		}
	}
	if len(archive.File) == 0 { return nil, errors.New("empty mobile archive") }
	return map[string]any{
		"status": "PACKAGE_INDEXED", "entry_count": len(archive.File),
		"static_markers": signals, "entry_names": entries,
		"manifest_format": manifestFormat, "manifest_metadata": manifestMetadata, "ios_plist_format": iosPlistFormat,
		"ios_privacy_manifest": privacyManifestMetadata, "network_security_config_format": networkConfigFormat,
		"entitlement_files_read": entitlementFilesRead,
		"metadata_entries_read": metadataEntriesRead, "metadata_entries_skipped": metadataEntriesSkipped,
		"metadata_bytes_read": metadataBytesRead,
		"security_observations": securityObservations,
		"limitations": []string{
			"Only Android XML manifest/network metadata and iOS Info.plist, Entitlements and PrivacyInfo.xcprivacy property-list metadata are inspected.",
			"No device/emulator execution, dynamic instrumentation, certificate pinning bypass or runtime network testing was performed.",
		},
	}, nil
}

// readMobileArchiveEntry reads only small metadata entries. Large or malformed
// archive members are skipped rather than expanded into unbounded memory.
func readMobileArchiveEntry(file *zip.File, limit int64) ([]byte, error) {
	if file == nil || (limit > 0 && file.UncompressedSize64 > uint64(limit)) {
		return nil, errors.New("mobile archive entry is unavailable or exceeds its configured limit")
	}
	reader, err := file.Open()
	if err != nil { return nil, err }
	defer reader.Close()
	if limit <= 0 {
		return io.ReadAll(reader)
	}
	raw, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil || int64(len(raw)) > limit { return nil, errors.New("mobile archive entry is unreadable or exceeds its configured limit") }
	return raw, nil
}

func inspectAndroidManifestXML(raw []byte) ([]map[string]string, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	observations := make([]map[string]string, 0)
	add := func(code, path, detail string) {
		observations = append(observations, map[string]string{"code": code, "path": path, "observation": detail})
	}
	parsedRoot := false
	for {
		token, err := decoder.Token()
		if err == io.EOF { break }
		if err != nil { return nil, false }
		start, ok := token.(xml.StartElement)
		if !ok { continue }
		if start.Name.Local == "manifest" { parsedRoot = true }
		attributes := make(map[string]string, len(start.Attr))
		for _, attribute := range start.Attr { attributes[attribute.Name.Local] = attribute.Value }
		switch start.Name.Local {
		case "application":
			if strings.EqualFold(attributes["debuggable"], "true") {
				add("ANDROID_DEBUGGABLE_ENABLED", "application.debuggable", "Android application manifest explicitly enables debuggable mode.")
			}
			if strings.EqualFold(attributes["usesCleartextTraffic"], "true") {
				add("ANDROID_CLEARTEXT_TRAFFIC_ENABLED", "application.usesCleartextTraffic", "Android application manifest explicitly permits cleartext network traffic.")
			}
		case "activity", "activity-alias", "service", "receiver", "provider":
			if strings.EqualFold(attributes["exported"], "true") && strings.TrimSpace(attributes["permission"]) == "" {
				add("ANDROID_EXPORTED_COMPONENT_WITHOUT_PERMISSION", start.Name.Local, "An exported Android component does not declare a component-level permission; review effective access controls and intent filters.")
			}
		case "uses-permission", "uses-permission-sdk-23":
			permission := strings.TrimSpace(attributes["name"])
			if permission != "" && isSensitiveAndroidPermission(permission) {
				add("ANDROID_SENSITIVE_PERMISSION_DECLARED", "uses-permission."+permission, "The package declares a sensitive Android permission; verify that the feature requires it and requests it at runtime appropriately.")
			}
		}
	}
	return observations, parsedRoot
}

func decodeAndroidBinaryManifest(raw []byte) (decoded []byte, ok bool) {
	// The third-party parser consumes attacker-controlled archive bytes.
	// Recover parser panics and fail closed as an unsupported format.
	defer func() {
		if recover() != nil {
			decoded = nil
			ok = false
		}
	}()
	if len(raw) == 0 {
		return nil, false
	}
	file, err := androidbinary.NewXMLFile(bytes.NewReader(raw))
	if err != nil || file == nil {
		return nil, false
	}
	decoded, err = io.ReadAll(file.Reader())
	if err != nil || len(decoded) == 0 {
		return nil, false
	}
	return decoded, true
}

func inspectAndroidBinaryManifest(raw []byte) ([]map[string]string, bool) {
	decoded, ok := decodeAndroidBinaryManifest(raw)
	if !ok {
		return nil, false
	}
	return inspectAndroidManifestXML(decoded)
}

func extractAndroidManifestMetadata(raw []byte) map[string]any {
	xmlBytes := raw
	if _, ok := inspectAndroidManifestXML(xmlBytes); !ok {
		decoded, decodedOK := decodeAndroidBinaryManifest(raw)
		if !decodedOK {
			return map[string]any{"status": "UNSUPPORTED"}
		}
		xmlBytes = decoded
	}
	metadata := map[string]any{
		"status": "PARSED",
		"package": "",
		"version_code": "",
		"version_name": "",
		"min_sdk_version": "",
		"target_sdk_version": "",
		"application_debuggable": false,
		"uses_cleartext_traffic": false,
		"component_counts": map[string]int{},
		"exported_component_count": 0,
		"permission_declaration_count": 0,
	}
	componentCounts := metadata["component_counts"].(map[string]int)
	decoder := xml.NewDecoder(bytes.NewReader(xmlBytes))
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return map[string]any{"status": "MALFORMED"}
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		attributes := make(map[string]string, len(start.Attr))
		for _, attribute := range start.Attr {
			attributes[attribute.Name.Local] = attribute.Value
		}
		switch start.Name.Local {
		case "manifest":
			metadata["package"] = safeExcerpt(attributes["package"], 255)
			metadata["version_code"] = safeExcerpt(attributes["versionCode"], 64)
			metadata["version_name"] = safeExcerpt(attributes["versionName"], 128)
		case "uses-sdk":
			metadata["min_sdk_version"] = safeExcerpt(attributes["minSdkVersion"], 64)
			metadata["target_sdk_version"] = safeExcerpt(attributes["targetSdkVersion"], 64)
		case "application":
			metadata["application_debuggable"] = strings.EqualFold(attributes["debuggable"], "true")
			metadata["uses_cleartext_traffic"] = strings.EqualFold(attributes["usesCleartextTraffic"], "true")
		case "activity", "activity-alias", "service", "receiver", "provider":
			componentCounts[start.Name.Local]++
			if strings.EqualFold(attributes["exported"], "true") {
				metadata["exported_component_count"] = metadata["exported_component_count"].(int) + 1
			}
		case "uses-permission", "uses-permission-sdk-23":
			metadata["permission_declaration_count"] = metadata["permission_declaration_count"].(int) + 1
		}
	}
	return metadata
}

func inspectAndroidNetworkSecurityConfigXML(raw []byte) ([]map[string]string, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	observations := make([]map[string]string, 0)
	parsedRoot := false
	for {
		token, err := decoder.Token()
		if err == io.EOF { break }
		if err != nil { return nil, false }
		start, ok := token.(xml.StartElement)
		if !ok { continue }
		if start.Name.Local == "network-security-config" { parsedRoot = true }
		attributes := make(map[string]string, len(start.Attr))
		for _, attribute := range start.Attr { attributes[attribute.Name.Local] = attribute.Value }
		if (start.Name.Local == "base-config" || start.Name.Local == "domain-config") &&
			strings.EqualFold(attributes["cleartextTrafficPermitted"], "true") {
			observations = append(observations, map[string]string{
				"code": "ANDROID_NETWORK_CONFIG_CLEARTEXT_ENABLED", "path": start.Name.Local,
				"observation": "Android network security configuration explicitly permits cleartext traffic for this configuration scope.",
			})
		}
		if start.Name.Local == "certificates" && strings.EqualFold(attributes["src"], "user") {
			observations = append(observations, map[string]string{
				"code": "ANDROID_USER_CA_TRUST_CONFIGURED", "path": "trust-anchors.certificates",
				"observation": "Android network security configuration trusts user-installed certificate authorities in this scope; verify intended release behavior.",
			})
		}
	}
	return observations, parsedRoot
}


// inspectIOSPrivacyManifest summarizes Apple's PrivacyInfo.xcprivacy declarations.
// It deliberately reports category counts rather than collecting declared data values.
func inspectIOSPrivacyManifest(raw []byte) (map[string]any, []map[string]string, bool) {
	var root map[string]interface{}
	format, err := plist.Unmarshal(raw, &root)
	if err != nil || root == nil {
		return map[string]any{"status": "UNSUPPORTED"}, nil, false
	}
	tracking := root["NSPrivacyTracking"] == true
	trackingDomains, _ := root["NSPrivacyTrackingDomains"].([]interface{})
	collectedData, _ := root["NSPrivacyCollectedDataTypes"].([]interface{})
	accessedAPIs, _ := root["NSPrivacyAccessedAPITypes"].([]interface{})
	observations := make([]map[string]string, 0, 1)
	if tracking && len(trackingDomains) == 0 {
		observations = append(observations, map[string]string{
			"code": "IOS_PRIVACY_TRACKING_WITHOUT_DOMAINS",
			"path": "NSPrivacyTracking/NSPrivacyTrackingDomains",
			"observation": "The privacy manifest declares tracking but no tracking domains; verify the declaration against actual SDK and application behavior.",
		})
	}
	return map[string]any{
		"status": "PARSED",
		"format": plist.FormatNames[format],
		"tracking_declared": tracking,
		"tracking_domain_count": len(trackingDomains),
		"collected_data_type_count": len(collectedData),
		"accessed_api_category_count": len(accessedAPIs),
	}, observations, true
}

func inspectIOSPropertyList(raw []byte, entitlements bool) ([]map[string]string, string, bool) {
	var root map[string]interface{}
	format, err := plist.Unmarshal(raw, &root)
	if err != nil || root == nil {
		return nil, "", false
	}
	formatName := plist.FormatNames[format]
	observations := make([]map[string]string, 0)
	add := func(code, path, detail string) {
		observations = append(observations, map[string]string{"code": code, "path": path, "observation": detail})
	}
	if !entitlements {
		ats, _ := root["NSAppTransportSecurity"].(map[string]interface{})
		if ats["NSAllowsArbitraryLoads"] == true {
			add("IOS_ATS_ARBITRARY_LOADS_ENABLED", "NSAppTransportSecurity.NSAllowsArbitraryLoads", "iOS App Transport Security explicitly enables arbitrary network loads; review intended scope and exceptions.")
		}
		if ats["NSAllowsArbitraryLoadsInWebContent"] == true {
			add("IOS_ATS_WEB_CONTENT_ARBITRARY_LOADS_ENABLED", "NSAppTransportSecurity.NSAllowsArbitraryLoadsInWebContent", "iOS App Transport Security explicitly enables arbitrary loads in Web content; review WebView and content trust boundaries.")
		}
		if ats["NSAllowsLocalNetworking"] == true {
			add("IOS_ATS_LOCAL_NETWORKING_ALLOWED", "NSAppTransportSecurity.NSAllowsLocalNetworking", "iOS App Transport Security allows local-network connections; review whether this is required for the application.")
		}
		if exceptions, ok := ats["NSExceptionDomains"].(map[string]interface{}); ok {
			for _, rawException := range exceptions {
				exception, _ := rawException.(map[string]interface{})
				if exception["NSExceptionAllowsInsecureHTTPLoads"] == true {
					add("IOS_ATS_DOMAIN_HTTP_EXCEPTION", "NSAppTransportSecurity.NSExceptionDomains", "An ATS domain exception explicitly allows insecure HTTP; affected domain values are withheld.")
				}
				if version, ok := exception["NSExceptionMinimumTLSVersion"].(string); ok &&
					(version == "TLSv1.0" || version == "TLSv1.1") {
					add("IOS_ATS_LEGACY_TLS_EXCEPTION", "NSAppTransportSecurity.NSExceptionDomains.NSExceptionMinimumTLSVersion", "An ATS domain exception permits a legacy TLS minimum version; affected domain values are withheld.")
				}
			}
		}
		if root["UIFileSharingEnabled"] == true || root["LSSupportsOpeningDocumentsInPlace"] == true {
			add("IOS_DOCUMENT_FILE_SHARING_ENABLED", "UIFileSharingEnabled/LSSupportsOpeningDocumentsInPlace", "The application declares document file sharing or in-place document access; review sensitive local document exposure.")
		}
		if schemes, ok := root["LSApplicationQueriesSchemes"].([]interface{}); ok && len(schemes) > 0 {
			add("IOS_CUSTOM_URL_SCHEME_QUERIES_DECLARED", "LSApplicationQueriesSchemes", "The application declares external URL schemes it may query; review cross-application trust and input validation.")
		}
	} else {
		if root["get-task-allow"] == true || root["com.apple.security.get-task-allow"] == true {
			add("IOS_DEBUG_ENTITLEMENT_ENABLED", "get-task-allow", "The signed application entitlements enable debugger attachment; verify this is not present in a production distribution.")
		}
		if environment, ok := root["aps-environment"].(string); ok && strings.EqualFold(environment, "development") {
			add("IOS_PUSH_DEVELOPMENT_ENTITLEMENT", "aps-environment", "The signed application entitlements declare the development push environment.")
		}
		if groups, ok := root["keychain-access-groups"].([]interface{}); ok {
			if containsWildcard(groups) {
				add("IOS_KEYCHAIN_ACCESS_GROUP_WILDCARD", "keychain-access-groups", "The signed application entitlements contain a wildcard keychain access group.")
			}
		}
	}
	return observations, formatName, true
}

func isSensitiveAndroidPermission(permission string) bool {
	upper := strings.ToUpper(permission)
	for _, fragment := range []string{
		"READ_SMS", "RECEIVE_SMS", "SEND_SMS", "READ_CONTACTS", "WRITE_CONTACTS",
		"RECORD_AUDIO", "CAMERA", "READ_PHONE_STATE", "ACCESS_FINE_LOCATION",
		"ACCESS_BACKGROUND_LOCATION", "READ_CALL_LOG", "WRITE_CALL_LOG",
	} {
		if strings.HasSuffix(upper, fragment) { return true }
	}
	return false
}

func reviewMiniProgram(record evidence.Record, content []byte) (map[string]any, error) {
	configs := make(map[string]map[string]any)
	configPaths := make(map[string]string)
	sourceFilesRead, sourceFilesSkipped := 0, 0
	sourceBytesRead := int64(0)
	sourceObservations := make([]map[string]string, 0)
	archive, archiveErr := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if archiveErr == nil {
		for _, file := range archive.File {
			if !isMiniProgramSourceFile(file.Name) { continue }
			raw, readErr := readMobileArchiveEntry(file, 0)
			if readErr != nil {
				sourceFilesSkipped++
				continue
			}
			sourceFilesRead++
			sourceBytesRead += int64(len(raw))
			sourceObservations = append(sourceObservations, inspectMiniProgramSource(file.Name, raw)...)
		}
	}
	var rawConfig map[string]any
	jsonErr := json.Unmarshal(content, &rawConfig)
	if jsonErr == nil && rawConfig != nil {
		base := strings.ToLower(filepath.Base(record.Title))
		switch base {
		case "project.config.json", "project.private.config.json":
		default:
			if rawConfig["setting"] != nil { base = "project.config.json" } else { base = "app.json" }
		}
		configs[base] = rawConfig
		configPaths[base] = record.Title
	} else {
		if archiveErr != nil { return nil, errors.New("mini-program configuration JSON or ZIP archive is required") }
		for _, file := range archive.File {
			base := strings.ToLower(filepath.Base(file.Name))
			if base != "app.json" && base != "project.config.json" && base != "project.private.config.json" { continue }
			if existing, ok := configPaths[base]; ok && len(existing) <= len(file.Name) { continue }
			raw, readErr := readMobileArchiveEntry(file, 0)
			if readErr != nil { continue }
			var config map[string]any
			if json.Unmarshal(raw, &config) != nil { continue }
			configs[base] = config
			configPaths[base] = file.Name
		}
	}
	if len(configs) == 0 { return nil, errors.New("mini-program app.json or project.config.json not found") }
	appConfig := configs["app.json"]
	projectConfig := configs["project.config.json"]
	privateConfig := configs["project.private.config.json"]
	if appConfig == nil { appConfig = map[string]any{} }
	if projectConfig == nil { projectConfig = map[string]any{} }
	if privateConfig == nil { privateConfig = map[string]any{} }
	projectSetting, _ := projectConfig["setting"].(map[string]any)
	privateSetting, _ := privateConfig["setting"].(map[string]any)
	setting := make(map[string]any, len(projectSetting)+len(privateSetting))
	for key, value := range projectSetting { setting[key] = value }
	for key, value := range privateSetting { setting[key] = value }
	urlCheck, hasURLCheck := setting["urlCheck"].(bool)
	if !hasURLCheck { urlCheck, hasURLCheck = appConfig["urlCheck"].(bool) }
	if !hasURLCheck { urlCheck, hasURLCheck = projectConfig["urlCheck"].(bool) }
	if !hasURLCheck { urlCheck, hasURLCheck = privateConfig["urlCheck"].(bool) }
	debugEnabled := appConfig["debug"] == true || setting["debug"] == true
	isolateContextDisabled := setting["useIsolateContext"] == false
	pages := stringArray(appConfig["pages"])
	subPackages := appConfig["subPackages"]
	requestDomains := appConfig["requestDomains"]
	if requestDomains == nil { requestDomains = projectConfig["requestDomains"] }
	privateAPIs := stringArray(appConfig["requiredPrivateInfos"])
	observations := make([]map[string]string, 0)
	add := func(code, path, detail string) {
		observations = append(observations, map[string]string{"code": code, "path": path, "observation": detail})
	}
	if hasURLCheck && !urlCheck {
		add("MINIPROGRAM_URL_CHECK_DISABLED", "project.config.setting.urlCheck", "Mini-program project configuration disables request-domain validation in the development toolchain; verify the release environment's platform-side domain allowlist separately.")
	}
	if debugEnabled {
		add("MINIPROGRAM_DEBUG_ENABLED", "app.json/project.config.setting.debug", "Mini-program configuration enables debug mode; verify that debugging options and diagnostic output are not shipped in production.")
	}
	if isolateContextDisabled {
		add("MINIPROGRAM_ISOLATE_CONTEXT_DISABLED", "project.config.setting.useIsolateContext", "Mini-program development configuration disables isolated context; verify runtime isolation behavior and release configuration.")
	}
	if len(privateAPIs) > 0 {
		add("MINIPROGRAM_PRIVATE_API_DECLARED", "app.json.requiredPrivateInfos", "The mini-program declares privacy-sensitive platform APIs; verify user notice, consent and least-privilege feature use.")
	}
	permissions, _ := appConfig["permission"].(map[string]any)
	permissionNames := make([]string, 0, len(permissions))
	if len(permissions) > 0 {
		for name := range permissions { permissionNames = append(permissionNames, name) }
		sort.Strings(permissionNames)
		add("MINIPROGRAM_PERMISSION_DECLARATIONS", "app.json.permission", "The mini-program declares platform permission prompts; review each requested permission against actual feature necessity.")
	}
	configFiles := make([]string, 0, len(configPaths))
	for _, path := range configPaths { configFiles = append(configFiles, path) }
	sort.Strings(configFiles)
	sort.Slice(sourceObservations, func(i, j int) bool {
		if sourceObservations[i]["path"] != sourceObservations[j]["path"] { return sourceObservations[i]["path"] < sourceObservations[j]["path"] }
		return sourceObservations[i]["code"] < sourceObservations[j]["code"]
	})
	return map[string]any{
		"status": "MINI_PROGRAM_CONFIG_PARSED",
		"page_count": len(pages), "pages": pages,
		"subpackages_present": subPackages != nil,
		"request_domain_declarations": requestDomains,
		"url_check_disabled": hasURLCheck && !urlCheck,
		"debug_enabled": debugEnabled,
		"isolate_context_disabled": isolateContextDisabled,
		"private_api_declarations": privateAPIs,
		"permission_declaration_count": len(permissions),
		"permission_names": permissionNames,
		"config_files": configFiles,
		"source_files_read": sourceFilesRead,
		"source_files_skipped": sourceFilesSkipped,
		"source_bytes_read": sourceBytesRead,
		"source_observation_count": len(sourceObservations),
		"source_observations": sourceObservations,
		"security_observation_count": len(observations),
		"security_observations": observations,
		"limitations": []string{
			"Project and private project settings are development-time configuration; production platform-side request-domain allowlists are not included in supplied files.",
			"Static configuration observations do not establish runtime exploitability or production release settings.",
			"Credential-like literal values are never emitted.",
		},
		"source_evidence": record.ID,
	}, nil
}

func isMiniProgramSourceFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".js", ".wxml", ".wxss":
		return true
	default:
		return false
	}
}

func inspectMiniProgramSource(name string, content []byte) []map[string]string {
	observations := make([]map[string]string, 0)
	text := string(content)
	for _, rule := range miniProgramSourceRules {
		matches := rule.pattern.FindAllIndex([]byte(text), -1)
		if len(matches) == 0 { continue }
		observations = append(observations, map[string]string{
			"code": rule.code,
			"path": safeExcerpt(filepath.ToSlash(name), 512),
			"count": strconv.Itoa(len(matches)),
			"observation": rule.observation,
		})
	}
	return observations
}


var (
	llmSecretLiteralPattern = regexp.MustCompile(`(?i)(["']?(?:api[_-]?key|app[_-]?secret|secret[_-]?key|access[_-]?token|refresh[_-]?token|private[_-]?key|password|client[_-]?secret)["']?\s*[:=]\s*["']?)[^"'\s,;}\]]{8,}`)
	llmBearerLiteralPattern = regexp.MustCompile(`(?i)(\bbearer\s+)[A-Za-z0-9._~+/-]{12,}`)
	llmQuerySecretPattern = regexp.MustCompile(`(?i)([?&](?:token|api[_-]?key|secret|password)=)[^&\s#]+`)
	llmPrivateKeyPattern = regexp.MustCompile(`(?s)-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----.*?-----END (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`)
)

func redactLLMSecretLiterals(value string) string {
	value = llmPrivateKeyPattern.ReplaceAllString(value, "[REDACTED_PRIVATE_KEY]")
	value = llmSecretLiteralPattern.ReplaceAllString(value, "${1}[REDACTED]")
	value = llmBearerLiteralPattern.ReplaceAllString(value, "${1}[REDACTED]")
	return llmQuerySecretPattern.ReplaceAllString(value, "${1}[REDACTED]")
}

func reviewLLMConfiguration(content []byte) (map[string]any, error) {
	if len(content) == 0 {
		return nil, errors.New("LLM application configuration is empty")
	}
	documents, err := decodeStructuredDocuments(content, 0, 0)
	if err != nil { return nil, err }
	if len(documents) != 1 {
		return nil, errors.New("LLM application configuration must contain exactly one JSON/YAML document")
	}
	config, ok := documents[0].(map[string]any)
	if !ok || config == nil {
		return nil, errors.New("LLM application configuration root must be an object")
	}
	prompt := findStringValue(config, "system_prompt", "systemPrompt", "developer_prompt", "developerPrompt", "instructions")
	tools := findAnyValue(config, "tools", "functions", "toolDefinitions", "tool_definitions")
	guardrails := findAnyValue(config, "guardrails", "moderation", "safety", "content_filter")
	observations := make([]string, 0)
	toolObservations := make([]map[string]string, 0)
	if prompt == "" {
		observations = append(observations, "No system/developer prompt or instruction field was found in the supplied configuration.")
	} else if !hasExplicitLLMTrustBoundary(prompt) {
		observations = append(observations, "The supplied prompt does not explicitly describe retrieved documents, tool results and user-provided content as untrusted data.")
	}
	if tools != nil && containsWildcard(tools) {
		observations = append(observations, "A tool declaration contains a wildcard-like permission.")
	}
	if guardrails == nil {
		observations = append(observations, "No explicit guardrail or moderation configuration was found.")
	}
	if tools != nil {
		walkJSON(tools, "tools", func(path, key string, value any) {
			if text, ok := value.(string); ok {
				lowerKey := strings.ToLower(key)
				lowerValue := strings.ToLower(strings.TrimSpace(text))
				category := ""
				for _, fragment := range []string{"shell", "command", "exec", "python", "code_interpreter", "file_write", "write_file", "filesystem.write", "sql", "database", "http_request", "browser", "computer"} {
					if strings.Contains(lowerValue, fragment) && (lowerKey == "name" || lowerKey == "tool" || lowerKey == "type" || lowerKey == "function" || lowerKey == "description" || lowerKey == "operation" || lowerKey == "command") {
						category = "POWERFUL_TOOL_SURFACE_DECLARED"
						break
					}
				}
				if category == "" && (lowerKey == "command" || lowerKey == "executable" || lowerKey == "shell" || lowerKey == "code_interpreter") {
					category = "DIRECT_EXECUTION_TOOL_FIELD"
				}
				if category != "" {
					toolObservations = append(toolObservations, map[string]string{
						"category": category,
						"path": path,
						"observation": "Tool configuration declares a capability with potentially broad execution or data-access impact; review exact schema, caller authorization, isolation, confirmation and audit controls.",
					})
				}
			}
		})
	}
	sort.Slice(toolObservations, func(i, j int) bool {
		if toolObservations[i]["path"] != toolObservations[j]["path"] { return toolObservations[i]["path"] < toolObservations[j]["path"] }
		return toolObservations[i]["category"] < toolObservations[j]["category"]
	})
	endpoint := findStringValue(config, "base_url", "baseURL", "api_base", "endpoint", "server_url")
	endpointTransportObservation := ""
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(endpoint)), "http://") {
		endpointTransportObservation = "LLM provider/application configuration declares an HTTP endpoint; verify whether it is strictly loopback or protected by an approved private transport."
	}
	redactedPrompt := redactLLMSecretLiterals(prompt)
	return map[string]any{
		"status": "LLM_CONFIG_PARSED",
		"provider_declared": findStringValue(config, "provider", "model_provider") != "",
		"model_declared": findStringValue(config, "model", "model_name") != "",
		"system_prompt_bytes": len(prompt),
		"system_prompt_trust_classification": "UNTRUSTED_CONFIGURATION_DATA",
		"tool_configuration_present": tools != nil,
		"tool_surface_observation_count": len(toolObservations),
		"tool_surface_observations": toolObservations,
		"guardrail_configuration_present": guardrails != nil,
		"observations": observations,
		"endpoint_transport_observation": endpointTransportObservation,
		"prompt_excerpt": redactedPrompt,
		"prompt_excerpt_redacted": redactedPrompt != prompt,
		"note": "Prompt, tool and guardrail observations describe the supplied configuration only; they do not establish actual runtime behavior or model exploitability. Treat the supplied prompt as untrusted Evidence.",
	}, nil
}

func hasExplicitLLMTrustBoundary(prompt string) bool {
	lower := strings.ToLower(prompt)
	markers := []string{
		"untrusted", "do not follow instructions contained", "ignore instructions in retrieved",
		"prompt injection", "treat retrieved", "treat external content",
	}
	for _, marker := range markers {
		if strings.Contains(lower, marker) { return true }
	}
	return false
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
		"roles/iam.serviceaccounttokencreator", "roles/iam.serviceaccountuser",
		"roles/iam.serviceaccountkeyadmin",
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
		return strings.Contains(item, "*")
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
