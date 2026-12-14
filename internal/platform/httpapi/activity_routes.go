package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
)

type activityRoutes struct {
	common *projectRoutes
	service *activity.Service
}

func registerActivityRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	service *activity.Service,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	common := &projectRoutes{
		authentication: authentication,
		projects: projects,
		logger: logger,
	}
	handler := &activityRoutes{common: common, service: service}
	mux.HandleFunc("GET /api/v1/projects/{projectID}/events", handler.list)
	mux.HandleFunc("GET /api/v1/projects/{projectID}/events/stream", handler.stream)
}

func (h *activityRoutes) list(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	after, err := parseActivityCursor(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_EVENT_CURSOR", "事件游标无效", r)
		return
	}
	items, err := h.service.ListProjectEvents(
		r.Context(), session.UserID, r.PathValue("projectID"), after, parseConsoleLimit(r, 100, 500),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	var next int64 = after
	if len(items) > 0 {
		next = items[len(items)-1].Sequence
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items, "next_sequence": next},
		"meta": requestMeta(r),
	})
}

func (h *activityRoutes) stream(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	projectID := r.PathValue("projectID")
	after, err := parseActivityCursor(r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_EVENT_CURSOR", "事件游标无效", r)
		return
	}
	if _, err := h.service.ListProjectEvents(r.Context(), session.UserID, projectID, after, 1); err != nil {
		h.writeError(w, r, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "SSE_UNAVAILABLE", "当前连接不支持实时事件流", r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 1000\n\n")
	flusher.Flush()

	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	heartbeat := time.NewTicker(10 * time.Second)
	defer heartbeat.Stop()
	deadline := time.NewTimer(25 * time.Second)
	defer deadline.Stop()

	for {
		items, err := h.service.ListProjectEvents(r.Context(), session.UserID, projectID, after, 200)
		if err != nil {
			h.common.logger.ErrorContext(r.Context(), "stream project activity events",
				slog.String("request_id", r.Header.Get("X-Request-ID")),
				slog.Any("error", err))
			_, _ = fmt.Fprint(w, "event: stream_error\ndata: {\"message\":\"activity event replay failed\"}\n\n")
			flusher.Flush()
			return
		}
		for _, item := range items {
			encoded, err := json.Marshal(item)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "id: %d\nevent: activity\ndata: %s\n\n", item.Sequence, encoded)
			if item.Sequence > after {
				after = item.Sequence
			}
		}
		if len(items) > 0 {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			return
		case <-poll.C:
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

func (h *activityRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, activity.ErrForbidden), errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有查看该项目活动的权限", r)
	case errors.Is(err, project.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "项目不存在或不可访问", r)
	case errors.Is(err, activity.ErrInvalidQuery):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "事件查询参数无效", r)
	default:
		h.common.logger.ErrorContext(r.Context(), "query project activity timeline",
			slog.String("request_id", r.Header.Get("X-Request-ID")),
			slog.Any("error", err))
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "加载项目活动失败", r)
	}
}

func parseActivityCursor(r *http.Request) (int64, error) {
	value := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if value == "" {
		value = strings.TrimSpace(r.URL.Query().Get("after"))
	}
	if value == "" {
		return 0, nil
	}
	sequence, err := strconv.ParseInt(value, 10, 64)
	if err != nil || sequence < 0 {
		return 0, activity.ErrInvalidQuery
	}
	return sequence, nil
}
