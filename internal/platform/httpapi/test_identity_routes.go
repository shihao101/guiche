package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/testidentity"
)

type testIdentityRoutes struct {
	common *projectRoutes
	service *testidentity.Service
}

type createTestIdentityRequest struct {
	EngagementID string `json:"engagement_id"`
	Name string `json:"name"`
	IdentityType string `json:"identity_type"`
	Username string `json:"username"`
	Secret string `json:"secret"`
	Roles []string `json:"roles"`
	HTTPAuthScheme string `json:"http_auth_scheme"`
	TargetOrigin string `json:"target_origin"`
	Notes string `json:"notes"`
}

func registerTestIdentityRoutes(mux *http.ServeMux, authentication *auth.Service, projects *project.Service, service *testidentity.Service, logger *slog.Logger) {
	if logger == nil { logger = slog.Default() }
	common := &projectRoutes{authentication: authentication, projects: projects, logger: logger}
	handler := &testIdentityRoutes{common: common, service: service}
	mux.HandleFunc("GET /api/v1/projects/{projectID}/test-identities", handler.list)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/test-identities", handler.create)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/test-identities/{identityID}/disable", handler.disable)
}

func (h *testIdentityRoutes) list(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.common.projects.RequireProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	items, err := h.service.List(r.Context(), projectID, strings.TrimSpace(r.URL.Query().Get("engagement_id")))
	if err != nil { h.writeError(w, r, err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *testIdentityRoutes) create(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.common.projects.RequireProjectPermission(r.Context(), session.UserID, projectID, "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	var input createTestIdentityRequest
	if !decodeAuthJSON(w, r, &input) { return }
	created, err := h.service.Create(r.Context(), session.UserID, testidentity.CreateInput{
		ProjectID: projectID, EngagementID: input.EngagementID, Name: input.Name,
		IdentityType: input.IdentityType, Username: input.Username, Secret: input.Secret,
		Roles: input.Roles, HTTPAuthScheme: input.HTTPAuthScheme,
		TargetOrigin: input.TargetOrigin, Notes: input.Notes,
	})
	if err != nil { h.writeError(w, r, err); return }
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": created, "meta": requestMeta(r)})
}

func (h *testIdentityRoutes) disable(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.common.projects.RequireProjectPermission(r.Context(), session.UserID, projectID, "assessment.manage"); err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := h.service.Disable(r.Context(), session.UserID, projectID, r.PathValue("identityID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *testIdentityRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, testidentity.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "测试身份配置无效；HTTP 凭据必须绑定 HTTPS Origin", r)
	case errors.Is(err, testidentity.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "测试身份或项目资源不存在", r)
	case errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有管理测试身份的权限", r)
	default:
		h.common.logger.ErrorContext(r.Context(), "test identity operation",
			slog.String("request_id", r.Header.Get("X-Request-ID")), slog.Any("error", err))
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "测试身份操作失败", r)
	}
}
