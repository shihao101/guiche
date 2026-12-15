package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/project"
)

type projectPermissionRepositoryStub struct {
	project.Repository
	err error
	calls int
}

func (s *projectPermissionRepositoryStub) CheckProjectPermission(context.Context, string, string, ...string) error {
	s.calls++
	return s.err
}

func TestProjectSkillBindingRoutesRequireProjectReadPermission(t *testing.T) {
	authRepository := &authRepositoryStub{
		permissionAllowed: true,
		session: &auth.SessionRecord{
			ID: "11111111-1111-4111-8111-111111111111",
			UserID: "22222222-2222-4222-8222-222222222222",
			Status: "ACTIVE",
			CSRFTokenHash: make([]byte, 32),
			ExpiresAt: time.Now().Add(time.Hour),
		},
	}
	authentication, err := auth.NewService(authRepository, auth.ServiceConfig{
		HMACKey: []byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL: 2*time.Minute, CaptchaMaxAttempts: 5,
		SessionTTL: 12*time.Hour, SessionIdleTimeout: 30*time.Minute,
	})
	if err != nil { t.Fatal(err) }
	projectRepository := &projectPermissionRepositoryStub{err: project.ErrForbidden}
	storage, err := project.NewStorageManager([]string{t.TempDir()})
	if err != nil { t.Fatal(err) }
	projects, err := project.NewService(projectRepository, storage)
	if err != nil { t.Fatal(err) }
	routes := &managedAdminRoutes{
		authentication: authentication, projects: projects,
		logger: slog.New(slog.NewTextHandler(io.Discard,nil)),
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/projects/33333333-3333-4333-8333-333333333333/skills", nil)
	request.SetPathValue("projectID", "33333333-3333-4333-8333-333333333333")
	request.AddCookie(&http.Cookie{Name:sessionCookieName,Value:"authenticated-session-token"})
	routes.listProjectSkillBindings(recorder,request)
	if recorder.Code != http.StatusNotFound { t.Fatalf("cross-project Skill list status=%d, want 404: %s",recorder.Code,recorder.Body.String()) }
	if projectRepository.calls != 1 { t.Fatalf("project permission checks=%d, want 1",projectRepository.calls) }
}

func TestProjectSkillBindingRoutesRejectWhenPlatformPermissionIsMissing(t *testing.T) {
	authRepository := &authRepositoryStub{
		permissionAllowed: false,
		session: &auth.SessionRecord{
			ID: "11111111-1111-4111-8111-111111111111",
			UserID: "22222222-2222-4222-8222-222222222222",
			Status: "ACTIVE",
			CSRFTokenHash: make([]byte, 32),
			ExpiresAt: time.Now().Add(time.Hour),
		},
	}
	authentication, err := auth.NewService(authRepository, auth.ServiceConfig{
		HMACKey: []byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL: 2*time.Minute, CaptchaMaxAttempts: 5,
		SessionTTL: 12*time.Hour, SessionIdleTimeout: 30*time.Minute,
	})
	if err != nil { t.Fatal(err) }
	projectRepository := &projectPermissionRepositoryStub{}
	storage, err := project.NewStorageManager([]string{t.TempDir()})
	if err != nil { t.Fatal(err) }
	projects, err := project.NewService(projectRepository, storage)
	if err != nil { t.Fatal(err) }
	routes := &managedAdminRoutes{authentication:authentication,projects:projects,logger:slog.New(slog.NewTextHandler(io.Discard,nil))}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/projects/33333333-3333-4333-8333-333333333333/skills", nil)
	request.AddCookie(&http.Cookie{Name:sessionCookieName,Value:"authenticated-session-token"})
	routes.listProjectSkillBindings(recorder,request)
	if recorder.Code != http.StatusForbidden { t.Fatalf("missing platform Skill permission status=%d, want 403: %s",recorder.Code,recorder.Body.String()) }
	if projectRepository.calls != 0 { t.Fatal("project permission was checked despite missing platform administration permission") }
}
