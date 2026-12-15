package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/runtime"
)

type runtimeRunListRepository interface {
	ListRuns(context.Context, string, string) ([]runtime.RuntimeRun, error)
}

type runtimeExecutionSnapshotRepository interface {
	GetRunExecutionSnapshot(context.Context, string, string) (runtime.RuntimeExecutionSnapshot, error)
}

type runtimeRoutes struct {
	authentication *auth.Service
	repository     runtime.Repository
	logger         *slog.Logger
}

type startRunRequest struct {
	Objective string `json:"objective"`
}

func registerRuntimeRoutes(mux *http.ServeMux, authentication *auth.Service, repository runtime.Repository, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	routes := &runtimeRoutes{authentication: authentication, repository: repository, logger: logger}
	mux.HandleFunc("POST /api/v1/projects/{projectID}/engagements/{engagementID}/runs", routes.startRun)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/runs/{runID}", routes.getRun)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/runs/{runID}/execution", routes.getRunExecution)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/runs", routes.listRuns)
}

func (h *runtimeRoutes) startRun(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	var input startRunRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	run, err := h.repository.StartUserRun(r.Context(), session.UserID, runtime.StartRunInput{
		ProjectID:      r.PathValue("projectID"),
		EngagementID:   r.PathValue("engagementID"),
		Objective:      strings.TrimSpace(input.Objective),
		IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")),
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusAccepted, map[string]any{
		"data": run,
		"meta": requestMeta(r),
	})
}

func (h *runtimeRoutes) listRuns(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	repository, ok := h.repository.(runtimeRunListRepository)
	if !ok {
		writeAPIError(w, http.StatusNotImplemented, "FEATURE_UNAVAILABLE", "Runtime Run 列表暂不可用", r)
		return
	}
	items, err := repository.ListRuns(r.Context(), session.UserID, r.PathValue("projectID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *runtimeRoutes) getRun(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	run, err := h.repository.GetRun(r.Context(), session.UserID, r.PathValue("projectID"), r.PathValue("runID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": run,
		"meta": requestMeta(r),
	})
}

func (h *runtimeRoutes) getRunExecution(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	projectID, runID := r.PathValue("projectID"), r.PathValue("runID")
	if _, err := h.repository.GetRun(r.Context(), session.UserID, projectID, runID); err != nil {
		h.writeError(w, r, err)
		return
	}
	repository, ok := h.repository.(runtimeExecutionSnapshotRepository)
	if !ok {
		writeAPIError(w, http.StatusNotImplemented, "FEATURE_UNAVAILABLE", "Runtime 执行详情暂不可用", r)
		return
	}
	snapshot, err := repository.GetRunExecutionSnapshot(r.Context(), projectID, runID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": snapshot,
		"meta": requestMeta(r),
	})
}

func (h *runtimeRoutes) session(w http.ResponseWriter, r *http.Request, requireCSRF bool) (*auth.SessionRecord, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		writeAPIError(w, http.StatusUnauthorized, "AUTH_SESSION_EXPIRED", "登录状态已失效，请重新登录", r)
		return nil, false
	}
	record, err := h.authentication.AuthenticateSession(r.Context(), cookie.Value)
	if err != nil {
		h.writeInternal(w, r, "authenticate Runtime API session", err)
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

func (h *runtimeRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, runtime.ErrRunNotAuthorized):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有启动测试活动的权限", r)
	case errors.Is(err, runtime.ErrRunNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "Runtime Run 不存在或不可访问", r)
	case errors.Is(err, runtime.ErrRunNotReady), errors.Is(err, runtime.ErrAuthorizationLost):
		writeAPIError(w, http.StatusConflict, "AUTHORIZATION_NOT_READY", "测试活动未就绪或缺少有效授权范围，无法启动", r)
	case errors.Is(err, runtime.ErrPlanInvalid):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "启动目标或测试指令无效", r)
	case errors.Is(err, runtime.ErrDuplicateRequest):
		writeAPIError(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "相同幂等键已用于不同的运行指令", r)
	default:
		h.writeInternal(w, r, "Runtime API operation", err)
	}
}

func (h *runtimeRoutes) writeInternal(w http.ResponseWriter, r *http.Request, operation string, err error) {
	h.logger.ErrorContext(r.Context(), operation,
		slog.String("request_id", r.Header.Get("X-Request-ID")),
		slog.Any("error", err),
	)
	writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用", r)
}
