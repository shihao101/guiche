package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
)

type projectRoutes struct {
	authentication *auth.Service
	projects       *project.Service
	logger         *slog.Logger
}

type createEngagementRequest struct {
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	AuthorizationID string   `json:"authorization_id"`
	Domains         []string `json:"domains"`
}

func registerProjectRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	routes := &projectRoutes{authentication: authentication, projects: projects, logger: logger}
	mux.HandleFunc("GET /api/v1/workspaces", routes.listWorkspaces)
	mux.HandleFunc("GET /api/v1/projects", routes.listProjects)
	mux.HandleFunc("POST /api/v1/projects", routes.createProject)
	mux.HandleFunc("GET /api/v1/projects/{projectID}", routes.getProject)
	mux.HandleFunc("PATCH /api/v1/projects/{projectID}", routes.updateProject)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/engagements", routes.listEngagements)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/engagements", routes.createEngagement)
	routes.registerAuthorizationRoutes(mux)
}

func (h *projectRoutes) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	items, err := h.projects.ListWorkspaces(r.Context(), session.UserID)
	if err != nil {
		h.writeError(w, r, "list workspaces", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) listProjects(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	workspaceID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if workspaceID == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "workspace_id 是必填参数", r)
		return
	}
	items, err := h.projects.ListProjects(r.Context(), session.UserID, workspaceID)
	if err != nil {
		h.writeError(w, r, "list projects", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) createProject(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	var input project.CreateProjectInput
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	created, err := h.projects.CreateProject(r.Context(), session.UserID, input)
	if err != nil {
		h.writeError(w, r, "create project", err)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{
		"data": created,
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) getProject(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	item, err := h.projects.GetProject(r.Context(), session.UserID, r.PathValue("projectID"))
	if err != nil {
		h.writeError(w, r, "get project", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *projectRoutes) updateProject(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	item, err := h.projects.UpdateProject(r.Context(), project.UpdateProjectInput{
		ProjectID:   r.PathValue("projectID"),
		UserID:      session.UserID,
		Name:        input.Name,
		Description: input.Description,
	})
	if err != nil {
		h.writeError(w, r, "update project", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *projectRoutes) listEngagements(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	items, err := h.projects.ListEngagements(r.Context(), session.UserID, r.PathValue("projectID"))
	if err != nil {
		h.writeError(w, r, "list engagements", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) createEngagement(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	var request createEngagementRequest
	if !decodeAuthJSON(w, r, &request) {
		return
	}
	item, err := h.projects.CreateEngagement(r.Context(), session.UserID, project.CreateEngagementInput{
		ProjectID:       r.PathValue("projectID"),
		Name:            request.Name,
		Description:     request.Description,
		AuthorizationID: request.AuthorizationID,
		Domains:         request.Domains,
	})
	if err != nil {
		h.writeError(w, r, "create engagement", err)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *projectRoutes) session(w http.ResponseWriter, r *http.Request, requireCSRF bool) (*auth.SessionRecord, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return nil, false
	}
	record, err := h.authentication.AuthenticateSession(r.Context(), cookie.Value)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "authenticate project API session",
			slog.String("request_id", r.Header.Get("X-Request-ID")), slog.Any("error", err))
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用", r)
		return nil, false
	}
	if record == nil {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return nil, false
	}
	if requireCSRF {
		csrfCookie, cookieErr := r.Cookie(csrfCookieName)
		if cookieErr != nil || !h.authentication.VerifyCSRF(record, csrfCookie.Value, r.Header.Get("X-CSRF-Token")) {
			writeAPIError(w, http.StatusForbidden, "CSRF_VALIDATION_FAILED", "请求安全校验失败，请刷新页面后重试", r)
			return nil, false
		}
	}
	return record, true
}

func (h *projectRoutes) writeError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	switch {
	case errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有执行此操作的权限", r)
	case errors.Is(err, project.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "请求的资源不存在或不可访问", r)
	case errors.Is(err, project.ErrInvalidInput), errors.Is(err, project.ErrInvalidStoragePath):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "输入数据或项目存储路径无效", r)
	case errors.Is(err, project.ErrStoragePathExists):
		writeAPIError(w, http.StatusConflict, "STORAGE_PATH_EXISTS", "项目存储目录已存在，请选择一个新目录", r)
	default:
		h.logger.ErrorContext(r.Context(), operation,
			slog.String("request_id", r.Header.Get("X-Request-ID")), slog.Any("error", err))
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用", r)
	}
}
