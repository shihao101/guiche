package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/shihao101/guiche/internal/assessment"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
)

type assessmentRoutes struct {
	common  *projectRoutes
	results *assessment.Service
}

func registerAssessmentRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	results *assessment.Service,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	common := &projectRoutes{authentication: authentication, projects: projects, logger: logger}
	handler := &assessmentRoutes{common: common, results: results}
	mux.HandleFunc("GET /api/v1/projects/{projectID}/engagements/{engagementID}/findings", handler.listFindings)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/engagements/{engagementID}/coverage", handler.listCoverage)
}

func (h *assessmentRoutes) listFindings(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, true)
}

func (h *assessmentRoutes) listCoverage(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, false)
}

func (h *assessmentRoutes) list(w http.ResponseWriter, r *http.Request, findings bool) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectID"))
	engagementID := strings.TrimSpace(r.PathValue("engagementID"))
	if projectID == "" || engagementID == "" {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "项目和测试活动标识不能为空", r)
		return
	}
	// Project access is checked before querying result rows. Repository queries
	// are separately constrained by both project_id and engagement_id.
	if _, err := h.common.projects.GetProject(r.Context(), session.UserID, projectID); err != nil {
		h.common.writeError(w, r, "authorize assessment result read", err)
		return
	}
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 500 {
			writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "limit 必须是 1 到 500 之间的整数", r)
			return
		}
		limit = parsed
	}
	filter := assessment.Filter{
		Status: strings.TrimSpace(r.URL.Query().Get("status")),
		Domain: strings.TrimSpace(r.URL.Query().Get("domain")),
		Limit:  limit,
	}
	if findings {
		items, err := h.results.ListFindings(r.Context(), projectID, engagementID, filter)
		if err != nil {
			h.writeError(w, r, err)
			return
		}
		writeAPIJSON(w, http.StatusOK, map[string]any{
			"data": map[string]any{"items": items},
			"meta": requestMeta(r),
		})
		return
	}
	result, err := h.results.ListCoverage(r.Context(), projectID, engagementID, filter)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": result,
		"meta": requestMeta(r),
	})
}

func (h *assessmentRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, assessment.ErrInvalidQuery) {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "筛选条件无效", r)
		return
	}
	h.common.logger.ErrorContext(r.Context(), "query assessment result",
		slog.String("request_id", r.Header.Get("X-Request-ID")),
		slog.Any("error", err))
	writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "无法加载测试结果", r)
}
