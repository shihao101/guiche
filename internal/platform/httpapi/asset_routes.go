package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/shihao101/guiche/internal/asset"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
)

type assetRoutes struct {
	common  *projectRoutes
	service *asset.Service
}

type createAssetRequest struct {
	EngagementID string         `json:"engagement_id"`
	AssetType    string         `json:"asset_type"`
	Domain       string         `json:"domain"`
	Name         string         `json:"name"`
	Identifier   string         `json:"identifier"`
	Criticality  string         `json:"criticality"`
	RiskPriority int            `json:"risk_priority"`
	Metadata     map[string]any `json:"metadata"`
}

type createAssetRelationRequest struct {
	SourceID   string `json:"source_asset_id"`
	TargetID   string `json:"target_asset_id"`
	Relation   string `json:"relation_type"`
	Confidence string `json:"confidence"`
	SourceRef  string `json:"source_ref"`
}

func registerAssetRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	service *asset.Service,
	logger *slog.Logger,
) {
	if logger == nil { logger = slog.Default() }
	common := &projectRoutes{authentication: authentication, projects: projects, logger: logger}
	handler := &assetRoutes{common: common, service: service}
	mux.HandleFunc("GET /api/v1/projects/{projectID}/assets", handler.list)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/assets", handler.create)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/assets/{assetID}/relations", handler.listRelations)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/asset-relations", handler.createRelation)
}

func (h *assetRoutes) list(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.common.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 500 {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "limit 必须是 1 到 500 之间的整数", r)
			return
		}
		limit = value
	}
	items, err := h.service.List(r.Context(), projectID, asset.Filter{
		EngagementID: strings.TrimSpace(r.URL.Query().Get("engagement_id")),
		AssetType: strings.TrimSpace(r.URL.Query().Get("asset_type")),
		Domain: strings.TrimSpace(r.URL.Query().Get("domain")),
		AuthorizationStatus: strings.TrimSpace(r.URL.Query().Get("authorization_status")),
		Limit: limit,
	})
	if err != nil { h.writeError(w, r, err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *assetRoutes) create(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.common.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	var input createAssetRequest
	if !decodeAuthJSON(w, r, &input) { return }
	created, err := h.service.Create(r.Context(), asset.CreateInput{
		ProjectID: projectID, EngagementID: input.EngagementID, AssetType: input.AssetType,
		Domain: input.Domain, Name: input.Name, Identifier: input.Identifier,
		Criticality: input.Criticality, RiskPriority: input.RiskPriority, Metadata: input.Metadata,
	})
	if err != nil { h.writeError(w, r, err); return }
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": created, "meta": requestMeta(r)})
}

func (h *assetRoutes) createRelation(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.common.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	var input createAssetRelationRequest
	if !decodeAuthJSON(w, r, &input) { return }
	created, err := h.service.CreateRelation(r.Context(), asset.CreateRelationInput{
		ProjectID: projectID, SourceID: input.SourceID, TargetID: input.TargetID,
		Relation: input.Relation, Confidence: input.Confidence, SourceRef: input.SourceRef,
	})
	if err != nil { h.writeError(w, r, err); return }
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": created, "meta": requestMeta(r)})
}

func (h *assetRoutes) listRelations(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok { return }
	projectID, assetID := r.PathValue("projectID"), r.PathValue("assetID")
	if err := h.common.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	items, err := h.service.ListRelations(r.Context(), projectID, assetID)
	if err != nil { h.writeError(w, r, err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *assetRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, asset.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "资产信息或关系数据无效", r)
	case errors.Is(err, asset.ErrDuplicate):
		writeAPIError(w, http.StatusConflict, "ASSET_ALREADY_EXISTS", "该资产标识已存在于当前项目", r)
	case errors.Is(err, asset.ErrNotFound), errors.Is(err, project.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "项目、测试活动或资产不存在", r)
	case errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有访问或管理资产的权限", r)
	default:
		h.common.logger.ErrorContext(r.Context(), "asset inventory operation",
			slog.String("request_id", r.Header.Get("X-Request-ID")), slog.Any("error", err))
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "资产清单操作失败", r)
	}
}

