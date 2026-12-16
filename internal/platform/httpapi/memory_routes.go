package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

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
	mux.HandleFunc("GET /api/v1/projects/{projectID}/memory/{memoryID}/versions", handler.listVersions)
	mux.HandleFunc("PATCH /api/v1/projects/{projectID}/memory/{memoryID}", handler.updateStatus)
	mux.HandleFunc("PATCH /api/v1/projects/{projectID}/memory/{memoryID}/expiration", handler.updateExpiration)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/memory/{memoryID}/relationships", handler.listRelationships)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/memory/{memoryID}/relationships", handler.createRelationship)
	mux.HandleFunc("PATCH /api/v1/projects/{projectID}/memory/relationships/{relationshipID}/status", handler.setRelationshipStatus)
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

type updateMemoryStatusRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type updateMemoryExpirationRequest struct {
	ValidUntil *time.Time `json:"valid_until"`
	Reason string `json:"reason"`
}

func (h *memoryRoutes) updateExpiration(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok { return }
	var input updateMemoryExpirationRequest
	if !decodeAuthJSON(w, r, &input) { return }
	if err := h.service.SetExpiration(r.Context(), session.UserID, r.PathValue("projectID"),
		r.PathValue("memoryID"), input.ValidUntil, input.Reason); err != nil {
		h.writeError(w, r, "update Project Memory expiration", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"memory_id": r.PathValue("memoryID"), "valid_until": input.ValidUntil},
		"meta": requestMeta(r),
	})
}

func (h *memoryRoutes) listVersions(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	items, err := h.service.ListVersions(r.Context(), session.UserID, r.PathValue("projectID"), r.PathValue("memoryID"))
	if err != nil {
		h.writeError(w, r, "list Project Memory versions", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *memoryRoutes) updateStatus(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok {
		return
	}
	var input updateMemoryStatusRequest
	if !decodeAuthJSON(w, r, &input) {
		return
	}
	status := strings.ToUpper(strings.TrimSpace(input.Status))
	if err := h.service.UpdateStatus(r.Context(), session.UserID,
		r.PathValue("projectID"), r.PathValue("memoryID"), status, input.Reason); err != nil {
		h.writeError(w, r, "update Project Memory lifecycle", err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"memory_id": r.PathValue("memoryID"), "status": status},
		"meta": requestMeta(r),
	})
}


type createMemoryRelationshipRequest struct {
	TargetMemoryID string `json:"target_memory_id"`
	RelationshipType string `json:"relationship_type"`
	Reason string `json:"reason"`
}

type setMemoryRelationshipStatusRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (h *memoryRoutes) listRelationships(w http.ResponseWriter,r *http.Request) {
	session,ok:=h.common.session(w,r,false)
	if !ok { return }
	items,err:=h.service.ListRelationships(r.Context(),session.UserID,r.PathValue("projectID"),r.PathValue("memoryID"))
	if err!=nil { h.writeError(w,r,"list Project Memory relationships",err);return }
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"items":items},"meta":requestMeta(r)})
}

func (h *memoryRoutes) createRelationship(w http.ResponseWriter,r *http.Request) {
	session,ok:=h.common.session(w,r,true)
	if !ok { return }
	var input createMemoryRelationshipRequest
	if !decodeAuthJSON(w,r,&input) { return }
	item,err:=h.service.CreateRelationship(r.Context(),memory.RelationshipInput{
		ProjectID:r.PathValue("projectID"),SourceMemoryID:r.PathValue("memoryID"),
		TargetMemoryID:input.TargetMemoryID,RelationshipType:input.RelationshipType,
		Reason:input.Reason,UserID:session.UserID,
	})
	if err!=nil { h.writeError(w,r,"create Project Memory relationship",err);return }
	writeAPIJSON(w,http.StatusCreated,map[string]any{"data":item,"meta":requestMeta(r)})
}

func (h *memoryRoutes) setRelationshipStatus(w http.ResponseWriter,r *http.Request) {
	session,ok:=h.common.session(w,r,true)
	if !ok { return }
	var input setMemoryRelationshipStatusRequest
	if !decodeAuthJSON(w,r,&input) { return }
	if err:=h.service.SetRelationshipStatus(r.Context(),session.UserID,r.PathValue("projectID"),r.PathValue("relationshipID"),input.Status,input.Reason);err!=nil {
		h.writeError(w,r,"change Project Memory relationship",err);return
	}
	writeAPIJSON(w,http.StatusOK,map[string]any{"data":map[string]any{"relationship_id":r.PathValue("relationshipID"),"status":strings.ToUpper(strings.TrimSpace(input.Status))},"meta":requestMeta(r)})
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
