package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/auth"
)

func TestParseActivityCursorPrefersLastEventID(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/v1/projects/project-1/events/stream?after=12", nil)
	request.Header.Set("Last-Event-ID", "27")

	cursor, err := parseActivityCursor(request)
	if err != nil {
		t.Fatalf("parse Last-Event-ID cursor: %v", err)
	}
	if cursor != 27 {
		t.Fatalf("activity cursor = %d, want Last-Event-ID 27", cursor)
	}
}

func TestParseActivityCursorUsesQueryFallback(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/v1/projects/project-1/events/stream?after=42", nil)

	cursor, err := parseActivityCursor(request)
	if err != nil {
		t.Fatalf("parse query activity cursor: %v", err)
	}
	if cursor != 42 {
		t.Fatalf("activity cursor = %d, want query cursor 42", cursor)
	}
}

func TestParseActivityCursorRejectsInvalidValues(t *testing.T) {
	for _, value := range []string{"-1", "abc", "9223372036854775808"} {
		request := httptest.NewRequest("GET", "/api/v1/projects/project-1/events/stream", nil)
		request.Header.Set("Last-Event-ID", value)
		if _, err := parseActivityCursor(request); err == nil {
			t.Errorf("parse invalid Last-Event-ID %q: expected an error", value)
		}
	}
}

type activityRouteRepositoryStub struct { events []activity.Event }

func (s *activityRouteRepositoryStub) ListProjectEvents(_ context.Context, projectID string, after int64, limit int) ([]activity.Event, error) {
	items := make([]activity.Event, 0)
	for _, item := range s.events {
		if item.ProjectID == projectID && item.Sequence > after {
			items = append(items, item)
			if len(items) >= limit { break }
		}
	}
	return items, nil
}

type activityRouteProjectAuthorizerStub struct{}

func (activityRouteProjectAuthorizerStub) CheckProjectPermission(_ context.Context, userID, projectID string, _ ...string) error {
	if userID != "activity-user" || projectID != "project-activity" { return activity.ErrForbidden }
	return nil
}

func TestActivityStreamReplaysOnlyEventsAfterLastEventID(t *testing.T) {
	authRepository := &authRepositoryStub{session:&auth.SessionRecord{
		ID:"11111111-1111-4111-8111-111111111111",
		UserID:"activity-user",
		Status:"ACTIVE",
		CSRFTokenHash:make([]byte,32),
		ExpiresAt:time.Now().Add(time.Hour),
	}}
	authentication, err := auth.NewService(authRepository, auth.ServiceConfig{
		HMACKey:[]byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL:2*time.Minute, CaptchaMaxAttempts:5,
		SessionTTL:12*time.Hour, SessionIdleTimeout:30*time.Minute,
	})
	if err != nil { t.Fatal(err) }
	repository := &activityRouteRepositoryStub{events:[]activity.Event{
		{ID:"event-1",ProjectID:"project-activity",Sequence:1,Type:"PLAN_CREATED",Severity:"INFO",Summary:"旧事件",Detail:map[string]any{}},
		{ID:"event-2",ProjectID:"project-activity",Sequence:2,Type:"AGENT_STARTED",Severity:"NOTICE",Summary:"续传事件",Detail:map[string]any{"agent_run_id":"agent-run-2"}},
	}}
	activityService, err := activity.NewService(repository, activityRouteProjectAuthorizerStub{})
	if err != nil { t.Fatal(err) }
	mux := http.NewServeMux()
	registerActivityRoutes(mux, authentication, nil, activityService, slog.New(slog.NewTextHandler(io.Discard,nil)))
	server := httptest.NewServer(mux)
	defer server.Close()

	requestCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, server.URL+"/api/v1/projects/project-activity/events/stream", nil)
	if err != nil { t.Fatal(err) }
	request.AddCookie(&http.Cookie{Name:sessionCookieName,Value:"valid-activity-session"})
	request.Header.Set("Last-Event-ID","1")
	response, err := http.DefaultClient.Do(request)
	if err != nil { t.Fatalf("connect to Activity SSE stream: %v",err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK { t.Fatalf("SSE status=%d, want 200",response.StatusCode) }
	if !strings.HasPrefix(response.Header.Get("Content-Type"),"text/event-stream") { t.Fatalf("SSE Content-Type=%q",response.Header.Get("Content-Type")) }

	scanner := bufio.NewScanner(response.Body)
	var eventData string
	var eventIDLine string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line,"id: ") { eventIDLine=line }
		if strings.HasPrefix(line,"data: ") {
			eventData=strings.TrimPrefix(line,"data: ")
			cancel()
			break
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err,context.Canceled) { t.Fatalf("read SSE stream: %v",err) }
	if eventIDLine!="id: 2" { t.Fatalf("SSE resumed event id=%q, want id: 2",eventIDLine) }
	if eventData=="" { t.Fatal("SSE stream returned no activity payload") }
	var received activity.Event
	if err := json.Unmarshal([]byte(eventData),&received); err != nil { t.Fatalf("decode SSE event: %v data=%s",err,eventData) }
	if received.Sequence!=2||received.ID!="event-2"||received.Type!="AGENT_STARTED" {
		t.Fatalf("SSE replay returned unexpected event: %+v",received)
	}
}
