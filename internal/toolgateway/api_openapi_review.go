package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/modelgateway"
	"gopkg.in/yaml.v3"
)

const maxOpenAPIDocumentBytes = 1 << 20

var openAPIMethods = []string{"get", "head", "post", "put", "patch", "delete", "options", "trace"}

type APIOpenAPIDocumentReviewHandler struct {
	clientFactory func(string) (*http.Client, error)
}

func NewAPIOpenAPIDocumentReviewHandler() *APIOpenAPIDocumentReviewHandler {
	return &APIOpenAPIDocumentReviewHandler{
		clientFactory: func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		},
	}
}

// Execute fetches one explicitly authorized OpenAPI document URL. It does not
// crawl documented routes or send requests to any operation listed in the spec.
func (h *APIOpenAPIDocumentReviewHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || request.Domain != "API" || request.CapabilityKey != "api.openapi_document_review" ||
		len(request.TargetRefs) != 1 || len(request.Parameters) != 0 {
		return nil, ErrInvalidRequest
	}
	target, err := apiEndpointURL(request.TargetRefs[0])
	if err != nil {
		return nil, err
	}
	factory := h.clientFactory
	if factory == nil {
		factory = func(target string) (*http.Client, error) {
			return modelgateway.NewProviderHTTPClient(modelgateway.ProtocolOpenAICompatible, target)
		}
	}
	client, err := factory(target)
	if err != nil {
		return nil, fmt.Errorf("OpenAPI document URL rejected by outbound network policy: %w", err)
	}
	if client == nil {
		return nil, errors.New("OpenAPI review HTTP client is unavailable")
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	requestCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errors.New("could not build exact OpenAPI document GET")
	}
	req.Header.Set("Accept", "application/vnd.oai.openapi+json, application/json, application/yaml, text/yaml;q=0.9, */*;q=0.1")
	req.Header.Set("User-Agent", "Guiche-Security-Assessment/1.0")
	req.Header.Set("Cache-Control", "no-cache")
	response, err := safeClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("single OpenAPI document GET failed: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxOpenAPIDocumentBytes+1))
	if err != nil {
		return nil, errors.New("could not read bounded OpenAPI document")
	}
	truncated := len(body) > maxOpenAPIDocumentBytes
	if truncated {
		body = body[:maxOpenAPIDocumentBytes]
	}
	hash := sha256.Sum256(body)
	result := map[string]any{
		"status": "OPENAPI_DOCUMENT_OBSERVED",
		"target_ref": request.TargetRefs[0],
		"request": map[string]any{"method": "GET", "redirects_followed": 0, "credentials_supplied": false, "query_parameters_supplied": false, "request_body_supplied": false},
		"response": map[string]any{
			"status_code": response.StatusCode,
			"content_type": safeExcerpt(response.Header.Get("Content-Type"), 256),
			"body_bytes": len(body),
			"body_truncated": truncated,
			"body_sha256": hex.EncodeToString(hash[:]),
		},
		"limitations": []string{
			"Exactly one HTTPS GET was sent to the exact authorized API_ENDPOINT document URL.",
			"No documented API operation, alternate route, server URL, reference URL or external resource was requested.",
			"No credentials, cookies, query parameters, request body or redirects were used.",
			"Only bounded structural metadata is returned; raw specification content and example values are not retained.",
			"Specification declarations may be stale or incomplete and do not prove runtime authorization behavior.",
		},
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 && !truncated {
		summary, parseErr := summarizeOpenAPIDocument(body)
		if parseErr != nil {
			result["document_status"] = "UNPARSEABLE"
			result["parse_error"] = safeExcerpt(parseErr.Error(), 240)
		} else {
			result["document_status"] = "PARSED"
			result["document"] = summary
		}
	} else if truncated {
		result["document_status"] = "TRUNCATED"
	} else {
		result["document_status"] = "HTTP_NON_SUCCESS"
	}
	return json.Marshal(result)
}

func summarizeOpenAPIDocument(body []byte) (map[string]any, error) {
	var document map[string]any
	if json.Unmarshal(body, &document) != nil {
		if err := yaml.Unmarshal(body, &document); err != nil {
			return nil, errors.New("document is neither valid OpenAPI JSON nor YAML")
		}
	}
	if document == nil {
		return nil, errors.New("OpenAPI document root must be an object")
	}
	openapiVersion, _ := document["openapi"].(string)
	swaggerVersion, _ := document["swagger"].(string)
	if !strings.HasPrefix(openapiVersion, "3.") && swaggerVersion != "2.0" {
		return nil, errors.New("document does not declare OpenAPI 3.x or Swagger 2.0")
	}
	paths, _ := document["paths"].(map[string]any)
	if paths == nil {
		return nil, errors.New("OpenAPI document does not contain a paths object")
	}
	methodCounts := make(map[string]int)
	routeMethods := make([]map[string]any, 0)
	anonymousOperations, securedOperations, unspecifiedOperations := 0, 0, 0
	globalSecurity, globalSecurityPresent := document["security"]
	for path, rawItem := range paths {
		pathItem, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		for _, method := range openAPIMethods {
			rawOperation, exists := pathItem[method]
			if !exists {
				continue
			}
			operation, ok := rawOperation.(map[string]any)
			if !ok {
				continue
			}
			methodCounts[strings.ToUpper(method)]++
			routeMethods = append(routeMethods, map[string]any{
				"path": safeExcerpt(path, 384),
				"method": strings.ToUpper(method),
				"operation_id_present": strings.TrimSpace(fmt.Sprint(operation["operationId"])) != "" && operation["operationId"] != nil,
				"parameters_declared": len(openAPIAsSlice(operation["parameters"])),
				"request_body_declared": operation["requestBody"] != nil,
				"responses_declared": len(openAPIAsMap(operation["responses"])),
			})
			security, operationHasSecurity := operation["security"]
			if operationHasSecurity {
				if len(openAPIAsSlice(security)) == 0 {
					anonymousOperations++
				} else {
					securedOperations++
				}
			} else if globalSecurityPresent {
				if len(openAPIAsSlice(globalSecurity)) == 0 {
					anonymousOperations++
				} else {
					securedOperations++
				}
			} else {
				unspecifiedOperations++
			}
		}
	}
	operationCount := 0
	for _, count := range methodCounts {
		operationCount += count
	}
	sort.Slice(routeMethods, func(i, j int) bool {
		if routeMethods[i]["path"] != routeMethods[j]["path"] {
			return fmt.Sprint(routeMethods[i]["path"]) < fmt.Sprint(routeMethods[j]["path"])
		}
		return fmt.Sprint(routeMethods[i]["method"]) < fmt.Sprint(routeMethods[j]["method"])
	})
	if len(routeMethods) > 200 {
		routeMethods = routeMethods[:200]
	}
	components, _ := document["components"].(map[string]any)
	securitySchemes := openAPIAsMap(components["securitySchemes"])
	if len(securitySchemes) == 0 {
		securitySchemes = openAPIAsMap(document["securityDefinitions"])
	}
	schemeNames := make([]string, 0, len(securitySchemes))
	for name := range securitySchemes {
		schemeNames = append(schemeNames, safeExcerpt(name, 128))
	}
	sort.Strings(schemeNames)
	servers := openAPIAsSlice(document["servers"])
	return map[string]any{
		"format": map[bool]string{true: "OPENAPI_3", false: "SWAGGER_2"}[openapiVersion != ""],
		"version": openapiVersionOrSwagger(openapiVersion, swaggerVersion),
		"path_count": len(paths),
		"operation_count": operationCount,
		"operation_sample_count": len(routeMethods),
		"method_counts": methodCounts,
		"operations": routeMethods,
		"security_scheme_count": len(securitySchemes),
		"security_scheme_names": schemeNames[:min(len(schemeNames), 100)],
		"anonymous_operations": anonymousOperations,
		"secured_operations": securedOperations,
		"security_unspecified_operations": unspecifiedOperations,
		"server_declaration_count": len(servers),
		"external_servers_requested": false,
		"external_references_followed": false,
		"note": "Operation and security metadata are declarations from the fetched document, not verified runtime behavior.",
	}, nil
}

func openAPIAsMap(value any) map[string]any {
	result, _ := value.(map[string]any)
	if result == nil {
		return map[string]any{}
	}
	return result
}

func openAPIAsSlice(value any) []any {
	result, _ := value.([]any)
	return result
}

func openapiVersionOrSwagger(openapi, swagger string) string {
	if openapi != "" {
		return openapi
	}
	return swagger
}
