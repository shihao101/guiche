package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/modelgateway"
)

const modelManagePermission = "platform.models.manage"

type modelAdminRoutes struct {
	authentication *auth.Service
	models         *modelgateway.Service
	logger         *slog.Logger
}

type providerRequest struct {
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
}

type modelRequest struct {
	ProviderID       string          `json:"provider_id"`
	Name             string          `json:"name"`
	DisplayName      string          `json:"display_name"`
	Capabilities     map[string]bool `json:"capabilities"`
	ContextWindow    int             `json:"context_window"`
	MaxOutputTokens  int             `json:"max_output_tokens"`
	RoutingPriority  int             `json:"routing_priority"`
	Enabled          bool            `json:"enabled"`
	CapabilitySource string          `json:"capability_source"`
}

func registerModelAdminRoutes(mux *http.ServeMux, authentication *auth.Service, models *modelgateway.Service, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	routes := &modelAdminRoutes{authentication: authentication, models: models, logger: logger}
	mux.HandleFunc("GET /api/v1/admin/model-providers", routes.listProviders)
	mux.HandleFunc("POST /api/v1/admin/model-providers", routes.createProvider)
	mux.HandleFunc("PUT /api/v1/admin/model-providers/{providerID}", routes.updateProvider)
	mux.HandleFunc("DELETE /api/v1/admin/model-providers/{providerID}", routes.deleteProvider)
	mux.HandleFunc("POST /api/v1/admin/model-providers/{providerID}/test", routes.testProvider)
	mux.HandleFunc("GET /api/v1/admin/model-providers/{providerID}/models", routes.discoverModels)
	mux.HandleFunc("GET /api/v1/admin/models", routes.listModels)
	mux.HandleFunc("POST /api/v1/admin/models", routes.createModel)
}

func (h *modelAdminRoutes) listProviders(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, false); !ok {
		return
	}
	items, err := h.models.ListProviders(r.Context())
	if err != nil {
		h.writeInternal(w, r, "list model providers", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) createProvider(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, true); !ok {
		return
	}
	var input providerRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	item, err := h.models.CreateProvider(r.Context(), modelgateway.ProviderInput{
		Name: input.Name, Protocol: modelgateway.Protocol(strings.ToUpper(strings.TrimSpace(input.Protocol))),
		BaseURL: input.BaseURL, APIKey: input.APIKey,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) updateProvider(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, true); !ok {
		return
	}
	var input providerRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	item, err := h.models.UpdateProvider(r.Context(), r.PathValue("providerID"), modelgateway.ProviderInput{
		Name: input.Name, Protocol: modelgateway.Protocol(strings.ToUpper(strings.TrimSpace(input.Protocol))),
		BaseURL: input.BaseURL, APIKey: input.APIKey,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) deleteProvider(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, true); !ok {
		return
	}
	if err := h.models.DeleteProvider(r.Context(), r.PathValue("providerID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *modelAdminRoutes) testProvider(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, true); !ok {
		return
	}
	result, err := h.models.TestProvider(r.Context(), r.PathValue("providerID"))
	if err != nil {
		status := http.StatusBadGateway
		code := "PROVIDER_TEST_FAILED"
		message := "模型服务连接测试失败"
		if errors.Is(err, modelgateway.ErrProviderNotFound) {
			status, code, message = http.StatusNotFound, "RESOURCE_NOT_FOUND", "模型 Provider 不存在"
		}
		writeAPIError(w, status, code, message, r)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": result, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) discoverModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, false); !ok {
		return
	}
	items, err := h.models.DiscoverModels(r.Context(), r.PathValue("providerID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) listModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, false); !ok {
		return
	}
	items, err := h.models.ListModels(r.Context(), strings.TrimSpace(r.URL.Query().Get("provider_id")))
	if err != nil {
		h.writeInternal(w, r, "list model configurations", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) createModel(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.authorize(w, r, true); !ok {
		return
	}
	var input modelRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	item, err := h.models.CreateModel(r.Context(), modelgateway.ModelInput{
		ProviderID: input.ProviderID, Name: input.Name, DisplayName: input.DisplayName,
		Capabilities: input.Capabilities, ContextWindow: input.ContextWindow,
		MaxOutputTokens: input.MaxOutputTokens, RoutingPriority: input.RoutingPriority,
		Enabled: input.Enabled, CapabilitySource: input.CapabilitySource,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *modelAdminRoutes) authorize(w http.ResponseWriter, r *http.Request, requireCSRF bool) (*auth.SessionRecord, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return nil, false
	}
	record, err := h.authentication.AuthenticateSession(r.Context(), cookie.Value)
	if err != nil {
		h.writeInternal(w, r, "authenticate model admin session", err)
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
	allowed, err := h.authentication.HasPermission(r.Context(), record.UserID, modelManagePermission)
	if err != nil {
		h.writeInternal(w, r, "check model administration permission", err)
		return nil, false
	}
	if !allowed {
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有模型管理权限", r)
		return nil, false
	}
	return record, true
}

func (h *modelAdminRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, modelgateway.ErrProviderNotFound), errors.Is(err, modelgateway.ErrModelNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "模型资源不存在", r)
	case errors.Is(err, modelgateway.ErrInvalidProvider), errors.Is(err, modelgateway.ErrInvalidModel):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error(), r)
	case errors.Is(err, modelgateway.ErrProviderUnavailable):
		writeAPIError(w, http.StatusServiceUnavailable, "PROVIDER_UNAVAILABLE", "模型 Provider 当前不可用", r)
	default:
		h.writeInternal(w, r, "model administration operation", err)
	}
}

func (h *modelAdminRoutes) writeInternal(w http.ResponseWriter, r *http.Request, operation string, err error) {
	h.logger.ErrorContext(r.Context(), operation,
		slog.String("request_id", r.Header.Get("X-Request-ID")),
		slog.Any("error", err),
	)
	writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用", r)
}
