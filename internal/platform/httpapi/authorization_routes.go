package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/project"
)

type authorizationScopeRequest struct {
	TargetType  string         `json:"target_type"`
	TargetValue string         `json:"target_value"`
	Action      string         `json:"action"`
	Constraints map[string]any `json:"constraints"`
}

type authorizationRequest struct {
	Name                   string                      `json:"name"`
	AuthorityName          string                      `json:"authority_name"`
	AuthorizationReference string                      `json:"authorization_reference"`
	AuthorizationSource    string                      `json:"authorization_source"`
	AuthorizationNote      string                      `json:"authorization_note"`
	ValidFrom              time.Time                   `json:"valid_from"`
	ValidUntil             *time.Time                  `json:"valid_until"`
	Confirmed              bool                        `json:"confirmed"`
	Scopes                 []authorizationScopeRequest `json:"scopes"`
}

type engagementReadyRequest struct {
	AuthorizationID string `json:"authorization_id"`
}

func (h *projectRoutes) registerAuthorizationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/projects/{projectID}/authorizations", h.listAuthorizations)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/authorizations", h.createAuthorization)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/authorizations/{authorizationID}/activate", h.activateAuthorization)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/engagements/{engagementID}/ready", h.setEngagementReady)
}

func (h *projectRoutes) listAuthorizations(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	items, err := h.projects.ListAuthorizations(r.Context(), session.UserID, r.PathValue("projectID"))
	if err != nil {
		h.writeError(w, r, "list project authorizations", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) createAuthorization(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	var request authorizationRequest
	if !decodeAuthJSON(w, r, &request) {
		return
	}
	scopes := make([]project.AuthorizationScopeInput, 0, len(request.Scopes))
	for _, scope := range request.Scopes {
		scopes = append(scopes, project.AuthorizationScopeInput{
			TargetType: scope.TargetType, TargetValue: scope.TargetValue,
			Action: scope.Action, Constraints: scope.Constraints,
		})
	}
	item, err := h.projects.CreateAuthorization(r.Context(), session.UserID, project.CreateAuthorizationInput{
		ProjectID: r.PathValue("projectID"),
		Name:      request.Name, AuthorityName: request.AuthorityName,
		AuthorizationReference: request.AuthorizationReference,
		AuthorizationSource:    strings.ToUpper(strings.TrimSpace(request.AuthorizationSource)),
		AuthorizationNote:      request.AuthorizationNote,
		ValidFrom:              request.ValidFrom, ValidUntil: request.ValidUntil,
		Confirmed: request.Confirmed, Scopes: scopes,
	})
	if err != nil {
		h.writeAuthorizationError(w, r, "create project authorization", err)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{
		"data": item,
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) activateAuthorization(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	item, err := h.projects.ActivateAuthorization(
		r.Context(), session.UserID, r.PathValue("projectID"), r.PathValue("authorizationID"),
	)
	if err != nil {
		h.writeAuthorizationError(w, r, "activate project authorization", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": item,
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) setEngagementReady(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	var request engagementReadyRequest
	if !decodeAuthJSON(w, r, &request) {
		return
	}
	item, err := h.projects.SetEngagementReady(
		r.Context(), session.UserID, r.PathValue("projectID"),
		r.PathValue("engagementID"), strings.TrimSpace(request.AuthorizationID),
	)
	if err != nil {
		h.writeAuthorizationError(w, r, "mark Engagement ready", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": item,
		"meta": requestMeta(r),
	})
}

func (h *projectRoutes) writeAuthorizationError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	switch {
	case errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有管理项目授权的权限", r)
	case errors.Is(err, project.ErrAuthorizationNotFound), errors.Is(err, project.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "授权或项目资源不存在", r)
	case errors.Is(err, project.ErrAuthorizationInvalid), errors.Is(err, project.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "AUTHORIZATION_INVALID", err.Error(), r)
	case errors.Is(err, project.ErrAuthorizationNotReady), errors.Is(err, project.ErrEngagementNotReady):
		writeAPIError(w, http.StatusConflict, "AUTHORIZATION_NOT_READY", "授权当前无效，或测试活动尚不能进入 READY 状态", r)
	default:
		h.logger.ErrorContext(r.Context(), operation,
			slog.String("request_id", r.Header.Get("X-Request-ID")),
			slog.Any("error", err),
		)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用", r)
	}
}
