package httpapi

import (
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"strconv"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/reporting"
)

type reportingRoutes struct {
	projectRoutes
	reports *reporting.Service
}

type generateReportRequest struct {
	Formats []reporting.Format `json:"formats"`
	IdempotencyKey string `json:"idempotency_key"`
	ChangeSummary string `json:"change_summary"`
}

func registerReportingRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	reports *reporting.Service,
	logger *slog.Logger,
) {
	if logger == nil { logger = slog.Default() }
	routes := &reportingRoutes{
		projectRoutes: projectRoutes{authentication: authentication, projects: projects, logger: logger},
		reports: reports,
	}
	mux.HandleFunc("GET /api/v1/projects/{projectID}/reports", routes.list)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/reports", routes.create)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/reports/{reportID}", routes.get)
	mux.HandleFunc("POST /api/v1/projects/{projectID}/reports/{reportID}/generate", routes.generate)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/reports/{reportID}/versions", routes.versions)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/reports/jobs/{jobID}", routes.job)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/reports/versions/{versionID}/artifacts", routes.artifacts)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/artifacts/{artifactID}/download", routes.download)
}

func (h *reportingRoutes) list(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report listing", err); return
	}
	items, err := h.reports.ListReports(r.Context(), projectID)
	if err != nil { h.writeReportingError(w, r, "list reports", err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *reportingRoutes) create(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report creation", err); return
	}
	var input reporting.CreateReportInput
	if !decodeAuthJSON(w, r, &input) { return }
	item, err := h.reports.CreateReport(r.Context(), projectID, session.UserID, input)
	if err != nil { h.writeReportingError(w, r, "create report", err); return }
	writeAPIJSON(w, http.StatusCreated, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *reportingRoutes) get(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report read", err); return
	}
	item, err := h.reports.GetReport(r.Context(), projectID, r.PathValue("reportID"))
	if err != nil { h.writeReportingError(w, r, "get report", err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *reportingRoutes) generate(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report generation", err); return
	}
	var request generateReportRequest
	if !decodeAuthJSON(w, r, &request) { return }
	item, err := h.reports.Generate(r.Context(), projectID, r.PathValue("reportID"), session.UserID, reporting.GenerateInput{
		Formats: request.Formats, IdempotencyKey: strings.TrimSpace(request.IdempotencyKey), ChangeSummary: request.ChangeSummary,
	})
	if err != nil { h.writeReportingError(w, r, "queue report generation", err); return }
	writeAPIJSON(w, http.StatusAccepted, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *reportingRoutes) job(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report job read", err); return
	}
	item, err := h.reports.GetJob(r.Context(), projectID, r.PathValue("jobID"))
	if err != nil { h.writeReportingError(w, r, "get report generation job", err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *reportingRoutes) versions(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report version listing", err); return
	}
	items, err := h.reports.ListVersions(r.Context(), projectID, r.PathValue("reportID"))
	if err != nil { h.writeReportingError(w, r, "list report versions", err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *reportingRoutes) artifacts(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report artifact listing", err); return
	}
	items, err := h.reports.ListArtifacts(r.Context(), projectID, r.PathValue("versionID"))
	if err != nil { h.writeReportingError(w, r, "list report artifacts", err); return }
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"items": items}, "meta": requestMeta(r)})
}

func (h *reportingRoutes) download(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false); if !ok { return }
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(r.Context(), session.UserID, projectID, "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		h.writeReportingError(w, r, "authorize report artifact download", err); return
	}
	artifact, content, err := h.reports.DownloadArtifact(r.Context(), projectID, r.PathValue("artifactID"))
	if err != nil { h.writeReportingError(w, r, "download report artifact", err); return }
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": artifact.Filename})
	w.Header().Set("Content-Type", artifact.MIMEType)
	w.Header().Set("Content-Length", stringInt64(artifact.SizeBytes))
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (h *reportingRoutes) writeReportingError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	switch {
	case errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有访问该项目报告的权限", r)
	case errors.Is(err, project.ErrNotFound), errors.Is(err, reporting.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "报告资源不存在或不可访问", r)
	case errors.Is(err, reporting.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "报告参数无效", r)
	case errors.Is(err, reporting.ErrIdempotencyConflict):
		writeAPIError(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "该幂等键已用于不同的报告请求，请重新提交", r)
	case errors.Is(err, reporting.ErrUnsupportedFormat):
		writeAPIError(w, http.StatusUnprocessableEntity, "REPORT_FORMAT_UNSUPPORTED", "当前版本尚未实现所选报告格式", r)
	case errors.Is(err, reporting.ErrArtifactNotReady):
		writeAPIError(w, http.StatusConflict, "ARTIFACT_NOT_READY", "报告文件尚未生成完成", r)
	case errors.Is(err, reporting.ErrArtifactIntegrity):
		writeAPIError(w, http.StatusUnprocessableEntity, "ARTIFACT_INTEGRITY_FAILED", "报告文件完整性校验失败", r)
	default:
		h.logger.ErrorContext(r.Context(), operation, slog.String("request_id", r.Header.Get("X-Request-ID")), slog.Any("error", err))
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "报告服务暂时不可用", r)
	}
}

func stringInt64(value int64) string {
	return strconv.FormatInt(value, 10)
}
