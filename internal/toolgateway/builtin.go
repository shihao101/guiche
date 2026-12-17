package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

type CoverageReviewHandler struct {
	pool *pgxpool.Pool
}

func NewCoverageReviewHandler(pool *pgxpool.Pool) (*CoverageReviewHandler, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required for coverage review")
	}
	return &CoverageReviewHandler{pool: pool}, nil
}

func (h *CoverageReviewHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	rows, err := h.pool.Query(ctx, `
		SELECT domain, status, COUNT(*)
		FROM coverage_items
		WHERE project_id = $1 AND engagement_id = $2
		GROUP BY domain, status
		ORDER BY domain, status
	`, request.ProjectID, request.EngagementID)
	if err != nil {
		return nil, fmt.Errorf("read Engagement coverage: %w", err)
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var domain, status string
		var count int
		if err := rows.Scan(&domain, &status, &count); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"domain": domain, "status": status, "count": count})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"status": "COVERAGE_READ",
		"items":  items,
		"note":   "Coverage state is read from PostgreSQL; the model cannot rewrite statuses through this capability.",
	})
}

type ReportDraftHandler struct{}

func (ReportDraftHandler) Execute(_ context.Context, request Request) ([]byte, error) {
	return json.Marshal(map[string]any{
		"status":             "REPORT_DRAFT_CONTEXT_READY",
		"project_id":         request.ProjectID,
		"engagement_id":      request.EngagementID,
		"task_id":            request.TaskID,
		"task_title":         request.TaskTitle,
		"authorized_targets": request.TargetRefs,
		"message":            "The report generator may only summarize existing evidence and candidate findings; it must not upgrade finding status.",
	})
}

type BuiltinRegistryOptions struct {
	KaliExecutor KaliExecutor
	HTTPIdentityResolver HTTPIdentityResolver
}

func NewBuiltinRegistry(store EvidenceReader, pool *pgxpool.Pool, kaliExecutors ...KaliExecutor) (*Registry, error) {
	if len(kaliExecutors) > 1 {
		return nil, errors.New("at most one Kali executor may be registered")
	}
	options := BuiltinRegistryOptions{}
	if len(kaliExecutors) == 1 { options.KaliExecutor = kaliExecutors[0] }
	return NewBuiltinRegistryWithOptions(store, pool, options)
}

func NewBuiltinRegistryWithOptions(store EvidenceReader, pool *pgxpool.Pool, options BuiltinRegistryOptions) (*Registry, error) {
	staticReview, err := NewStaticArtifactReviewHandler(store)
	if err != nil {
		return nil, err
	}
	coverage, err := NewCoverageReviewHandler(pool)
	if err != nil {
		return nil, err
	}
	registry := NewRegistry()
	handlers := []struct {
		key     string
		handler Handler
	}{
		{"builtin.web.passive_metadata", NewWebPassiveMetadataHandler()},
		{"builtin.web.safe_endpoint_probe", NewWebSafeEndpointProbeHandler()},
		{"builtin.web.well_known_resource_review", NewWebWellKnownResourceHandler()},
		{"builtin.api.schema_review", HandlerFunc(staticReview.Execute)},
		{"builtin.api.safe_endpoint_probe", NewAPISafeEndpointProbeHandler(options.HTTPIdentityResolver)},
		{"builtin.mobile.backend_endpoint_probe", NewDomainHTTPSProbeHandler("MOBILE_APP", "mobile.backend_endpoint_probe", options.HTTPIdentityResolver)},
		{"builtin.mini_program.backend_endpoint_probe", NewDomainHTTPSProbeHandler("MINI_PROGRAM", "mini_program.backend_endpoint_probe", options.HTTPIdentityResolver)},
		{"builtin.cloud.api_endpoint_probe", NewDomainHTTPSProbeHandler("CLOUD", "cloud.api_endpoint_probe", options.HTTPIdentityResolver)},
		{"builtin.api.openapi_document_review", NewAPIOpenAPIDocumentReviewHandler()},
		{"builtin.cloud.configuration_review", HandlerFunc(staticReview.Execute)},
		{"builtin.cloud.public_resource_probe", NewCloudPublicResourceProbeHandler()},
		{"builtin.mobile.static_review", HandlerFunc(staticReview.Execute)},
		{"builtin.mini_program.static_review", HandlerFunc(staticReview.Execute)},
		{"builtin.llm.application_review", HandlerFunc(staticReview.Execute)},
		{"builtin.llm.safe_endpoint_probe", NewLLMSafeEndpointProbeHandler()},
		{"builtin.llm.interaction_probe", NewLLMInteractionProbeHandler(options.HTTPIdentityResolver)},
		{"builtin.evidence.analysis", HandlerFunc(staticReview.Execute)},
		{"builtin.coverage.review", coverage},
		{"builtin.report.draft", ReportDraftHandler{}},
	}
	if options.KaliExecutor != nil {
		handler, err := NewKaliTCPFingerprintHandler(options.KaliExecutor)
		if err != nil {
			return nil, err
		}
		handlers = append(handlers, struct {
			key     string
			handler Handler
		}{kaliTCPFingerprintTool, handler})
		udpHandler, err := NewKaliUDPServiceFingerprintHandler(options.KaliExecutor)
		if err != nil { return nil, err }
		handlers = append(handlers, struct {
			key string
			handler Handler
		}{kaliUDPServiceFingerprintTool, udpHandler})
	}
	for _, item := range handlers {
		if err := registry.Register(item.key, item.handler); err != nil {
			return nil, err
		}
	}
	return registry, nil
}
