package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/memory"
	"github.com/shihao101/guiche/internal/project"
)

type memoryRoutes struct {
	common  *projectRoutes
	service *memory.Service
}

type reviewMemoryCandidateRequest struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func registerMemoryRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	service *memory.Service,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	handler := &memoryRoutes{
		common:  &projectRoutes{authentication: authentication, projects: projects, logger: logger},
		service: service,
	}
	mux.HandleFunc("GET /api/v1/projects/{projectID}/memory", handler.list)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/memory/candidates/{candidateID}/review", handler.reviewCandidate)
}

// list returns only this Project's Memory records and pending review candidates.
// Global Memory never appears in a Project management response.
func (h *memoryRoutes) list(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	projectID := r.PathValue("projectID")
	status := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status")))
	records, err := h.service.ListProjectRecords(r.Context(), session.UserID, projectID, status)
	if err != nil {
		h.writeError(w, r, "list Project Memory records", err)
		return
	}
	candidates, err := h.service.ListPendingCandidates(r.Context(), session.UserID, projectID)
	if err != nil {
		h.writeError(w, r, "list pending Project Memory candidates", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"items": records,
			"pending_candidates": candidates,
		},
		"meta": requestMeta(r),
	})
}

func (h *memoryRoutes) reviewCandidate(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok {
		return
	}
	var input reviewMemoryCandidateRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	decision := strings.ToUpper(strings.TrimSpace(input.Decision))
	err := h.service.ReviewCandidate(
		r.Context(), session.UserID, r.PathValue("projectID"),
		r.PathValue("candidateID"), decision, input.Reason,
	)
	if err != nil {
		h.writeError(w, r, "review Project Memory candidate", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{
			"candidate_id": r.PathValue("candidateID"),
			"decision": decision,
		},
		"meta": requestMeta(r),
	})
}

func (h *memoryRoutes) writeError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	switch {
	case errors.Is(err, memory.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Memory 请求参数无效", r)
	case errors.Is(err, memory.ErrForbidden), errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有访问或审核此项目 Memory 的权限", r)
	case errors.Is(err, memory.ErrNotFound), errors.Is(err, project.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "项目或 Memory Candidate 不存在", r)
	default:
		h.common.logger.ErrorContext(r.Context(), operation,
			slog.String("request_id", r.Header.Get("X-Request-ID")),
			slog.Any("error", err),
		)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Memory 操作失败", r)
	}
}
