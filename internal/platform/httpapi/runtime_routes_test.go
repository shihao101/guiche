package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/runtime"
)

type runtimeSnapshotRouteRepositoryStub struct {
	runtime.Repository
	getRunErr error
	getRunCalls int
	snapshot runtime.RuntimeExecutionSnapshot
	snapshotCalls int
}

func (s *runtimeSnapshotRouteRepositoryStub) GetRun(context.Context, string, string, string) (runtime.RuntimeRun, error) {
	s.getRunCalls++
	if s.getRunErr != nil { return runtime.RuntimeRun{}, s.getRunErr }
	return runtime.RuntimeRun{ID: "run-1", ProjectID: "project-1"}, nil
}

func (s *runtimeSnapshotRouteRepositoryStub) GetRunExecutionSnapshot(context.Context, string, string) (runtime.RuntimeExecutionSnapshot, error) {
	s.snapshotCalls++
	return s.snapshot, nil
}

func newRuntimeRouteTestMux(t *testing.T, repository runtime.Repository, session *auth.SessionRecord) *http.ServeMux {
	t.Helper()
	authRepository := &authRepositoryStub{session: session}
	authentication, err := auth.NewService(authRepository, auth.ServiceConfig{
		HMACKey: []byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL: 2*time.Minute, CaptchaMaxAttempts: 5,
		SessionTTL: 12*time.Hour, SessionIdleTimeout: 30*time.Minute,
	})
	if err != nil { t.Fatal(err) }
	mux := http.NewServeMux()
	registerRuntimeRoutes(mux, authentication, repository, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return mux
}

func runtimeRouteSession() *auth.SessionRecord {
	return &auth.SessionRecord{
		ID: "11111111-1111-4111-8111-111111111111",
		UserID: "22222222-2222-4222-8222-222222222222",
		Status: "ACTIVE",
		CSRFTokenHash: make([]byte, 32),
		ExpiresAt: time.Now().Add(time.Hour),
	}
}

func TestRuntimeExecutionRouteRequiresAuthenticatedRunVisibilityBeforeSnapshot(t *testing.T) {
	t.Parallel()
	unauthenticatedRepo := &runtimeSnapshotRouteRepositoryStub{}
	unauthenticatedMux := newRuntimeRouteTestMux(t, unauthenticatedRepo, nil)
	unauthenticatedResponse := httptest.NewRecorder()
	unauthenticatedRequest := httptest.NewRequest(http.MethodGet, "/api/v1/projects/project-1/runs/run-1/execution", nil)
	unauthenticatedMux.ServeHTTP(unauthenticatedResponse, unauthenticatedRequest)
	if unauthenticatedResponse.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated execution snapshot status=%d, want 401: %s", unauthenticatedResponse.Code, unauthenticatedResponse.Body.String())
	}
	if unauthenticatedRepo.getRunCalls != 0 || unauthenticatedRepo.snapshotCalls != 0 {
		t.Fatalf("unauthenticated request reached repository: GetRun=%d snapshot=%d", unauthenticatedRepo.getRunCalls, unauthenticatedRepo.snapshotCalls)
	}

	forbiddenRepo := &runtimeSnapshotRouteRepositoryStub{getRunErr: runtime.ErrRunNotFound}
	forbiddenMux := newRuntimeRouteTestMux(t, forbiddenRepo, runtimeRouteSession())
	forbiddenResponse := httptest.NewRecorder()
	forbiddenRequest := httptest.NewRequest(http.MethodGet, "/api/v1/projects/project-1/runs/run-1/execution", nil)
	forbiddenRequest.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "authenticated-session-token"})
	forbiddenMux.ServeHTTP(forbiddenResponse, forbiddenRequest)
	if forbiddenResponse.Code != http.StatusNotFound {
		t.Fatalf("inaccessible Run snapshot status=%d, want 404: %s", forbiddenResponse.Code, forbiddenResponse.Body.String())
	}
	if forbiddenRepo.getRunCalls != 1 || forbiddenRepo.snapshotCalls != 0 {
		t.Fatalf("snapshot read was not gated by Run visibility: GetRun=%d snapshot=%d", forbiddenRepo.getRunCalls, forbiddenRepo.snapshotCalls)
	}
}

func TestRuntimeExecutionRouteReturnsAgentMessageAndCheckpointHistory(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	repository := &runtimeSnapshotRouteRepositoryStub{snapshot: runtime.RuntimeExecutionSnapshot{
		RunID: "run-1",
		Agents: []runtime.RuntimeAgentSnapshot{{
			ID: "agent-1",
			Checkpoints: []runtime.RuntimeCheckpointSnapshot{{ID: "checkpoint-1", CheckpointNumber: 1, CheckpointType: "PRE_TOOL", StateHash: strings.Repeat("a", 64), CurrentTurn: 1, CurrentStep: 2, CreatedAt: created}},
			LatestCheckpoint: &runtime.RuntimeCheckpointSnapshot{ID: "checkpoint-1", CheckpointNumber: 1, CheckpointType: "PRE_TOOL", StateHash: strings.Repeat("a", 64), CurrentTurn: 1, CurrentStep: 2, CreatedAt: created},
		}},
		Messages: []runtime.RuntimeAgentMessageSnapshot{{
			ID: "message-1", SenderProfileName: "API_SECURITY_SPECIALIST", ReceiverProfileName: "GENERAL_EVIDENCE_ANALYST",
			MessageType: "REVIEW_REQUEST", CorrelationID: "correlation-1", ContentSchema: "agent_message_v1",
			Content: map[string]any{"summary": "review this evidence"},
			TrustClassification: map[string]any{"claims": "UNVERIFIED"}, Status: "ACKNOWLEDGED", Attempts: 1, CreatedAt: created, AcknowledgedAt: &created,
		}},
	}}
	mux := newRuntimeRouteTestMux(t, repository, runtimeRouteSession())
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/projects/project-1/runs/run-1/execution", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "authenticated-session-token"})
	mux.ServeHTTP(response, request)
	if response.Code != http.StatusOK { t.Fatalf("execution snapshot status=%d, want 200: %s", response.Code, response.Body.String()) }
	if repository.getRunCalls != 1 || repository.snapshotCalls != 1 { t.Fatalf("repository calls GetRun=%d snapshot=%d", repository.getRunCalls, repository.snapshotCalls) }
	var envelope struct { Data runtime.RuntimeExecutionSnapshot `json:"data"` }
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil { t.Fatalf("decode execution snapshot response: %v", err) }
	if envelope.Data.RunID != "run-1" || len(envelope.Data.Messages) != 1 || len(envelope.Data.Agents) != 1 || len(envelope.Data.Agents[0].Checkpoints) != 1 {
		t.Fatalf("execution snapshot response omitted collaboration or checkpoint history: %+v", envelope.Data)
	}
	if envelope.Data.Messages[0].Content["summary"] != "review this evidence" || envelope.Data.Messages[0].TrustClassification["claims"] != "UNVERIFIED" {
		t.Fatalf("execution snapshot response lost structured message provenance: %+v", envelope.Data.Messages[0])
	}
}
