package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/project"
)

type evidenceRoutes struct {
	projectRoutes
	store *evidence.Service
}

const maxEvidenceUploadBytes = evidence.MaxEvidenceBytes

var evidenceMIMEByExtension = map[string]string{
	".json":  "application/json",
	".yaml":  "application/yaml",
	".yml":   "application/yaml",
	".txt":   "text/plain",
	".md":    "text/markdown",
	".apk":   "application/vnd.android.package-archive",
	".ipa":   "application/zip",
	".zip":   "application/zip",
	".plist": "application/xml",
	".xml":   "application/xml",
}

func registerEvidenceRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	store *evidence.Service,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	routes := &evidenceRoutes{
		projectRoutes: projectRoutes{
			authentication: authentication,
			projects: projects,
			logger: logger,
		},
		store: store,
	}
	mux.HandleFunc("POST /api/v1/projects/{projectID}/engagements/{engagementID}/evidence", routes.upload)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/engagements/{engagementID}/evidence", routes.list)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/evidence/{evidenceID}/content", routes.download)
}

func (h *evidenceRoutes) upload(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, true)
	if !ok {
		return
	}
	projectID := r.PathValue("projectID")
	engagementID := r.PathValue("engagementID")
	if err := h.projects.CheckProjectPermission(
		r.Context(), session.UserID, projectID, "assessment.execute", "assessment.manage",
	); err != nil {
		h.writeEvidenceError(w, r, err)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxEvidenceUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "EVIDENCE_TOO_LARGE", "单个证据文件最大为 16 MiB", r)
		} else {
			writeAPIError(w, http.StatusBadRequest, "INVALID_MULTIPART_FORM", "上传表单格式无效", r)
		}
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "EVIDENCE_FILE_REQUIRED", "请选择一个证据文件", r)
		return
	}
	defer file.Close()

	filename := safeEvidenceFilename(header.Filename)
	extension := strings.ToLower(filepath.Ext(filename))
	contentType, supported := evidenceMIMEByExtension[extension]
	if !supported {
		writeAPIError(w, http.StatusUnsupportedMediaType, "EVIDENCE_TYPE_UNSUPPORTED", "当前版本仅接受 JSON/YAML/TXT/MD/APK/IPA/ZIP/PLIST/XML 文件", r)
		return
	}
	if header.Size <= 0 || header.Size > maxEvidenceUploadBytes {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "EVIDENCE_TOO_LARGE", "证据文件为空或超过 16 MiB", r)
		return
	}
	content, err := io.ReadAll(io.LimitReader(file, maxEvidenceUploadBytes+1))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "EVIDENCE_READ_FAILED", "读取证据文件失败", r)
		return
	}
	if len(content) == 0 || len(content) > maxEvidenceUploadBytes {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "EVIDENCE_TOO_LARGE", "证据文件为空或超过 16 MiB", r)
		return
	}
	if err := validateEvidenceUpload(extension, content); err != nil {
		writeAPIError(w, http.StatusUnprocessableEntity, "EVIDENCE_CONTENT_INVALID", err.Error(), r)
		return
	}
	summary := strings.TrimSpace(r.FormValue("summary"))
	if len(summary) > 4000 {
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "证据摘要不能超过 4000 个字符", r)
		return
	}
	if summary == "" {
		summary = "User-uploaded evidence file: " + filename
	}
	item, err := h.store.Save(r.Context(), evidence.SaveInput{
		ProjectID: projectID,
		EngagementID: engagementID,
		SourceType: "USER_UPLOAD",
		SourceRef: "upload://" + filename,
		Title: filename,
		Summary: summary,
		ContentType: contentType,
		Content: content,
	})
	if err != nil {
		h.logger.ErrorContext(r.Context(), "save uploaded project evidence",
			slog.String("request_id", r.Header.Get("X-Request-ID")),
			slog.Any("error", err),
		)
		writeAPIError(w, http.StatusUnprocessableEntity, "EVIDENCE_SAVE_FAILED", "保存证据失败；请确认项目存储目录可用", r)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{
		"data": item,
		"meta": requestMeta(r),
	})
}

func (h *evidenceRoutes) list(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(
		r.Context(), session.UserID, projectID, "assessment.read", "evidence.read", "assessment.execute", "assessment.manage",
	); err != nil {
		h.writeEvidenceError(w, r, err)
		return
	}
	items, err := h.store.ListForEngagement(r.Context(), projectID, r.PathValue("engagementID"), 100)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "EVIDENCE_LIST_FAILED", "加载证据列表失败", r)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items},
		"meta": requestMeta(r),
	})
}

func (h *evidenceRoutes) download(w http.ResponseWriter, r *http.Request) {
	session, ok := h.session(w, r, false)
	if !ok {
		return
	}
	projectID := r.PathValue("projectID")
	if err := h.projects.CheckProjectPermission(
		r.Context(), session.UserID, projectID, "assessment.read", "evidence.read", "assessment.execute", "assessment.manage",
	); err != nil {
		h.writeEvidenceError(w, r, err)
		return
	}
	item, content, err := h.store.Read(r.Context(), projectID, r.PathValue("evidenceID"))
	if err != nil {
		if errors.Is(err, evidence.ErrEvidenceNotFound) {
			writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "证据不存在或不可访问", r)
		} else {
			writeAPIError(w, http.StatusUnprocessableEntity, "EVIDENCE_INTEGRITY_FAILED", "证据文件完整性校验失败", r)
		}
		return
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": item.Title})
	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(content)))
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (h *evidenceRoutes) writeEvidenceError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, project.ErrForbidden) {
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有访问该项目证据的权限", r)
		return
	}
	if errors.Is(err, project.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "项目不存在或不可访问", r)
		return
	}
	h.logger.ErrorContext(r.Context(), "authorize project evidence operation",
		slog.String("request_id", r.Header.Get("X-Request-ID")),
		slog.Any("error", err),
	)
	writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "服务暂时不可用", r)
}

func safeEvidenceFilename(value string) string {
	value = filepath.Base(strings.ReplaceAll(value, "\\", "/"))
	value = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, value)
	value = strings.TrimSpace(value)
	if value == "" {
		return "uploaded-evidence"
	}
	runes := []rune(value)
	if len(runes) > 180 {
		value = string(runes[:180])
	}
	return value
}

func validateEvidenceUpload(extension string, content []byte) error {
	switch extension {
	case ".json":
		if !json.Valid(content) {
			return errors.New("JSON 文件内容无效")
		}
	case ".zip", ".ipa", ".apk":
		if len(content) < 4 || content[0] != 'P' || content[1] != 'K' {
			return errors.New("ZIP/APK/IPA 文件头无效")
		}
	case ".plist", ".xml":
		trimmed := strings.TrimSpace(string(content))
		if !strings.HasPrefix(trimmed, "<?xml") && !strings.HasPrefix(trimmed, "<plist") && !strings.HasPrefix(trimmed, "<!DOCTYPE") {
			return errors.New("XML/PLIST 文件内容无效")
		}
	case ".yaml", ".yml", ".txt", ".md":
		if !utf8.Valid(content) {
			return errors.New("文本文件必须是有效 UTF-8")
		}
	}
	return nil
}
