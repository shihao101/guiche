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

	"github.com/shihao101/guiche/internal/agentconsole"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/runtime"
)

type agentConsoleRoutes struct {
	common  projectRoutes
	console *agentconsole.Service
}

type createConversationRequest struct {
	ProjectID      string         `json:"project_id"`
	EngagementID   string         `json:"engagement_id"`
	Title          string         `json:"title"`
	ModelPreference map[string]any `json:"model_preference"`
}

type updateConversationRequest struct {
	Title string `json:"title"`
}

type sendConsoleMessageRequest struct {
	Content string `json:"content"`
}

type consoleMessageResponse struct {
	Message      agentconsole.Message `json:"message"`
	Turn         agentconsole.Turn    `json:"turn"`
	RuntimeRunID string                `json:"runtime_run_id"`
	RuntimeStatus string               `json:"runtime_status"`
}

func registerAgentConsoleRoutes(
	mux *http.ServeMux,
	authentication *auth.Service,
	projects *project.Service,
	console *agentconsole.Service,
	logger *slog.Logger,
) {
	if logger == nil {
		logger = slog.Default()
	}
	handler := &agentConsoleRoutes{
		common: projectRoutes{
			authentication: authentication,
			projects: projects,
			logger: logger,
		},
		console: console,
	}
	const base = "/api/v1/agent-console"
	mux.HandleFunc("POST "+base+"/conversations", handler.createConversation)
	mux.HandleFunc("GET "+base+"/conversations", handler.listConversations)
	mux.HandleFunc("GET "+base+"/conversations/{conversationID}", handler.getConversation)
	mux.HandleFunc("PATCH "+base+"/conversations/{conversationID}", handler.updateConversation)
	mux.HandleFunc("DELETE "+base+"/conversations/{conversationID}", handler.deleteConversation)
	mux.HandleFunc("GET "+base+"/conversations/{conversationID}/messages", handler.listMessages)
	mux.HandleFunc("POST "+base+"/conversations/{conversationID}/messages", handler.sendMessage)
	mux.HandleFunc("GET "+base+"/conversations/{conversationID}/turns", handler.listTurns)
	mux.HandleFunc("GET "+base+"/conversations/{conversationID}/turns/{turnID}", handler.getTurn)
	mux.HandleFunc("GET "+base+"/conversations/{conversationID}/turns/{turnID}/agents", handler.listAgents)
	mux.HandleFunc("GET "+base+"/conversations/{conversationID}/events", handler.streamEvents)
}

func (h *agentConsoleRoutes) createConversation(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok {
		return
	}
	var body createConversationRequest
	if !decodeConsoleJSON(w, r, &body) {
		return
	}
	item, err := h.console.CreateConversation(r.Context(), session.UserID, agentconsole.CreateConversationInput{
		ProjectID: body.ProjectID,
		EngagementID: body.EngagementID,
		Title: body.Title,
		ModelPreference: body.ModelPreference,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusCreated, map[string]any{
		"data": item, "meta": requestMeta(r),
	})
}

func (h *agentConsoleRoutes) listConversations(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	limit := parseConsoleLimit(r, 40, 100)
	items, err := h.console.ListConversations(r.Context(), session.UserID, r.URL.Query().Get("project_id"), limit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items}, "meta": requestMeta(r),
	})
}

func (h *agentConsoleRoutes) getConversation(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	item, err := h.console.GetConversation(r.Context(), session.UserID, r.PathValue("conversationID"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *agentConsoleRoutes) updateConversation(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok {
		return
	}
	var body updateConversationRequest
	if !decodeConsoleJSON(w, r, &body) {
		return
	}
	item, err := h.console.UpdateConversationTitle(
		r.Context(), session.UserID, r.PathValue("conversationID"), body.Title,
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *agentConsoleRoutes) deleteConversation(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok {
		return
	}
	if err := h.console.DeleteConversation(r.Context(), session.UserID, r.PathValue("conversationID")); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *agentConsoleRoutes) listMessages(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	limit := parseConsoleLimit(r, 80, 200)
	items, err := h.console.ListMessages(r.Context(), session.UserID, r.PathValue("conversationID"), limit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items}, "meta": requestMeta(r),
	})
}

func (h *agentConsoleRoutes) sendMessage(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, true)
	if !ok {
		return
	}
	var body sendConsoleMessageRequest
	if !decodeConsoleJSON(w, r, &body) {
		return
	}
	result, err := h.console.SendMessage(r.Context(), session.UserID, agentconsole.SendMessageInput{
		ConversationID: r.PathValue("conversationID"),
		Content: body.Content,
		IdempotencyKey: strings.TrimSpace(r.Header.Get("Idempotency-Key")),
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusAccepted, map[string]any{
		"data": consoleMessageResponse{
			Message: result.Message, Turn: result.Turn,
			RuntimeRunID: result.RuntimeRunID, RuntimeStatus: result.RuntimeStatus,
		},
		"meta": requestMeta(r),
	})
}

func (h *agentConsoleRoutes) listTurns(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	items, err := h.console.ListTurns(
		r.Context(), session.UserID, r.PathValue("conversationID"), parseConsoleLimit(r, 40, 100),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items}, "meta": requestMeta(r),
	})
}

func (h *agentConsoleRoutes) getTurn(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	item, err := h.console.GetTurn(
		r.Context(), session.UserID, r.PathValue("conversationID"), r.PathValue("turnID"),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"data": item, "meta": requestMeta(r)})
}

func (h *agentConsoleRoutes) listAgents(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	items, err := h.console.ListAgentDispatches(
		r.Context(), session.UserID, r.PathValue("conversationID"), r.PathValue("turnID"),
	)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{
		"data": map[string]any{"items": items}, "meta": requestMeta(r),
	})
}

func (h *agentConsoleRoutes) streamEvents(w http.ResponseWriter, r *http.Request) {
	session, ok := h.common.session(w, r, false)
	if !ok {
		return
	}
	conversationID := r.PathValue("conversationID")
	if _, err := h.console.GetConversation(r.Context(), session.UserID, conversationID); err != nil {
		h.writeError(w, r, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "SSE_UNAVAILABLE", "当前连接不支持实时事件流", r)
		return
	}
	cursor := int64(0)
	cursorText := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if cursorText == "" {
		cursorText = strings.TrimSpace(r.URL.Query().Get("after"))
	}
	if cursorText != "" {
		value, err := strconv.ParseInt(cursorText, 10, 64)
		if err != nil || value < 0 {
			writeAPIError(w, http.StatusBadRequest, "INVALID_EVENT_CURSOR", "事件游标格式无效", r)
			return
		}
		cursor = value
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 1000\n\n")
	flusher.Flush()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	deadline := time.NewTimer(25 * time.Second)
	defer deadline.Stop()
	heartbeat := time.NewTicker(10 * time.Second)
	defer heartbeat.Stop()

	for {
		items, err := h.console.ListTurnEvents(r.Context(), session.UserID, conversationID, cursor, 200)
		if err != nil {
			h.loggerError(r, err)
			_, _ = fmt.Fprint(w, "event: stream_error\ndata: {\"message\":\"event replay failed\"}\n\n")
			flusher.Flush()
			return
		}
		for _, item := range items {
			encoded, err := json.Marshal(item)
			if err != nil {
				continue
			}
			// Use the standard SSE message event for every persisted event type.
			// Clients can consume new Runtime event kinds without an allowlist.
			_, _ = fmt.Fprintf(w, "id: %d\nevent: message\ndata: %s\n\n",
				item.Sequence, encoded)
			if item.Sequence > cursor {
				cursor = item.Sequence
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
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		case <-ticker.C:
		}
	}
}

func (h *agentConsoleRoutes) loggerError(r *http.Request, err error) {
	h.common.logger.ErrorContext(r.Context(), "stream Agent Console events",
		slog.String("request_id", r.Header.Get("X-Request-ID")),
		slog.Any("error", err),
	)
}

func (h *agentConsoleRoutes) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, agentconsole.ErrForbidden), errors.Is(err, runtime.ErrAuthorizationLost):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有执行该对话操作或授权范围已失效", r)
	case errors.Is(err, agentconsole.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "对话或执行记录不存在", r)
	case errors.Is(err, agentconsole.ErrInvalidInput), errors.Is(err, runtime.ErrPlanInvalid):
		writeAPIError(w, http.StatusBadRequest, "VALIDATION_ERROR", "对话输入或项目上下文无效", r)
	case errors.Is(err, agentconsole.ErrTurnActive):
		writeAPIError(w, http.StatusConflict, "TURN_ALREADY_ACTIVE", "当前对话已有正在执行的指令，请等待完成后再发送", r)
	case errors.Is(err, agentconsole.ErrIdempotencyConflict):
		writeAPIError(w, http.StatusConflict, "IDEMPOTENCY_KEY_REUSED", "同一个请求标识不能用于不同的指令内容", r)
	case errors.Is(err, project.ErrForbidden):
		writeAPIError(w, http.StatusForbidden, "PERMISSION_DENIED", "当前账号没有访问该项目的权限", r)
	case errors.Is(err, project.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "RESOURCE_NOT_FOUND", "项目或测试活动不存在", r)
	default:
		h.loggerError(r, err)
		writeAPIError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "对话操作未能完成，请检查项目授权、模型和 Runtime 状态", r)
	}
}

func decodeConsoleJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", "请求 JSON 格式无效或字段不受支持", r)
		return false
	}
	if decoder.Decode(&struct{}{}) == nil {
		writeAPIError(w, http.StatusBadRequest, "INVALID_JSON", "请求包含多余 JSON 内容", r)
		return false
	}
	return true
}

func parseConsoleLimit(r *http.Request, fallback, maximum int) int {
	value := strings.TrimSpace(r.URL.Query().Get("limit"))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	if parsed > maximum {
		return maximum
	}
	return parsed
}

func safeSSEEventName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "message"
	}
	var builder strings.Builder
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' {
			builder.WriteRune(char)
		}
	}
	if builder.Len() == 0 {
		return "message"
	}
	return builder.String()
}
