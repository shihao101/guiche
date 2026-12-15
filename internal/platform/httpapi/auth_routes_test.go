package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/runtime"
)

type authRepositoryStub struct {
	mu               sync.Mutex
	challengeID      string
	challengeImage   []byte
	challengeBinding []byte
	session *auth.SessionRecord
	permissionAllowed bool
}

func (s *authRepositoryStub) CreateCaptchaChallenge(_ context.Context, id string, _, binding, imagePNG []byte, _ string, _ time.Duration, _ int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.challengeID = id
	s.challengeImage = append([]byte(nil), imagePNG...)
	s.challengeBinding = append([]byte(nil), binding...)
	return nil
}

func (s *authRepositoryStub) GetCaptchaImage(_ context.Context, id string, binding []byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != s.challengeID || !auth.ConstantTimeDigestEqual(binding, s.challengeBinding) {
		return nil, nil
	}
	return append([]byte(nil), s.challengeImage...), nil
}

func (s *authRepositoryStub) ConsumeCaptchaChallenge(context.Context, string, []byte, []byte) (bool, error) {
	return false, nil
}

func (s *authRepositoryStub) FindUserByUsername(context.Context, string) (auth.User, error) {
	return auth.User{}, auth.ErrUserNotFound
}

func (s *authRepositoryStub) IsLoginRateLimited(context.Context, []byte, string) (bool, error) {
	return false, nil
}

func (s *authRepositoryStub) RecordLoginAttempt(context.Context, string, []byte, string, auth.LoginOutcome, string) error {
	return nil
}

func (s *authRepositoryStub) CreateSession(context.Context, string, string, []byte, []byte, string, string, time.Time) error {
	return errors.New("unexpected session creation in anonymous route tests")
}

func (s *authRepositoryStub) FindSessionByTokenHash(context.Context, []byte, time.Duration) (*auth.SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil { return nil, nil }
	record := *s.session
	record.CSRFTokenHash = append([]byte(nil), s.session.CSRFTokenHash...)
	return &record, nil
}

func (s *authRepositoryStub) RevokeSession(context.Context, string) error {
	return nil
}

func (s *authRepositoryStub) RevokeUserSessions(context.Context, string) error {
	return nil
}

func (s *authRepositoryStub) UpdateLastLogin(context.Context, string) error {
	return nil
}

func (s *authRepositoryStub) HasPermission(context.Context, string, string) (bool, error) {
	return s.permissionAllowed, nil
}

func (s *authRepositoryStub) BootstrapInitialAdmin(context.Context, auth.BootstrapInput) (auth.BootstrapResult, error) {
	return auth.BootstrapResult{}, errors.New("unexpected administrator bootstrap in HTTP tests")
}

func newAuthTestServer(t *testing.T) *Server {
	t.Helper()
	repository := &authRepositoryStub{}
	service, err := auth.NewService(repository, auth.ServiceConfig{
		HMACKey:            []byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL:         2 * time.Minute,
		CaptchaMaxAttempts: 5,
		SessionTTL:         12 * time.Hour,
		SessionIdleTimeout: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("create authentication service: %v", err)
	}
	cfg := config.Config{
		HTTPAddr:          "127.0.0.1:0",
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       time.Second,
		WriteTimeout:      time.Second,
		IdleTimeout:       time.Second,
		ShutdownTimeout:   time.Second,
	}
	return NewWithDependencies(
		cfg,
		BuildInfo{Version: "test"},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		Dependencies{Authentication: service},
	)
}

func TestCaptchaRouteReturnsBoundPNGImage(t *testing.T) {
	t.Parallel()
	api := newAuthTestServer(t)

	challengeRecorder := httptest.NewRecorder()
	challengeRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/captcha", nil)
	api.httpServer.Handler.ServeHTTP(challengeRecorder, challengeRequest)
	if challengeRecorder.Code != http.StatusOK {
		t.Fatalf("CAPTCHA status = %d, want %d: %s", challengeRecorder.Code, http.StatusOK, challengeRecorder.Body.String())
	}

	var envelope map[string]any
	if err := json.Unmarshal(challengeRecorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode CAPTCHA response: %v", err)
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		t.Fatalf("CAPTCHA response has no data object: %#v", envelope)
	}
	captchaID, _ := data["captcha_id"].(string)
	imageURL, _ := data["image_url"].(string)
	if captchaID == "" || imageURL == "" {
		t.Fatalf("CAPTCHA response is incomplete: %#v", data)
	}
	var bindingCookie *http.Cookie
	for _, cookie := range challengeRecorder.Result().Cookies() {
		if cookie.Name == captchaBindingCookie {
			bindingCookie = cookie
		}
	}
	if bindingCookie == nil || !bindingCookie.HttpOnly || bindingCookie.Path != "/api/v1/auth" {
		t.Fatalf("anonymous binding cookie is missing or unsafe: %+v", bindingCookie)
	}

	imageResponse := httptest.NewRecorder()
	imageRequest := httptest.NewRequest(http.MethodGet, imageURL, nil)
	imageRequest.AddCookie(bindingCookie)
	api.httpServer.Handler.ServeHTTP(imageResponse, imageRequest)
	if imageResponse.Code != http.StatusOK || imageResponse.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("CAPTCHA image response status/type = %d/%q", imageResponse.Code, imageResponse.Header().Get("Content-Type"))
	}
	if imageResponse.Header().Get("Cache-Control") == "" || len(imageResponse.Body.Bytes()) == 0 {
		t.Fatal("CAPTCHA image response must be non-empty and non-cacheable")
	}
}

func TestCaptchaImageCannotBeReadWithoutBindingCookie(t *testing.T) {
	t.Parallel()
	api := newAuthTestServer(t)

	challengeRecorder := httptest.NewRecorder()
	api.httpServer.Handler.ServeHTTP(challengeRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/captcha", nil))
	var envelope map[string]any
	if err := json.Unmarshal(challengeRecorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	data, _ := envelope["data"].(map[string]any)
	imageURL, _ := data["image_url"].(string)

	imageResponse := httptest.NewRecorder()
	imageRequest := httptest.NewRequest(http.MethodGet, imageURL, nil)
	api.httpServer.Handler.ServeHTTP(imageResponse, imageRequest)
	if imageResponse.Code != http.StatusNotFound {
		t.Fatalf("unbound CAPTCHA image status = %d, want %d", imageResponse.Code, http.StatusNotFound)
	}
}

func TestSessionAndLogoutRequireAuthentication(t *testing.T) {
	t.Parallel()
	api := newAuthTestServer(t)

	for _, route := range []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/v1/auth/session"},
		{method: http.MethodPost, path: "/api/v1/auth/logout"},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(route.method, route.path, nil)
		api.httpServer.Handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Errorf("%s %s status = %d, want %d", route.method, route.path, recorder.Code, http.StatusUnauthorized)
		}
	}
}

func TestLoginFailureDoesNotRevealAccountExistence(t *testing.T) {
	t.Parallel()
	api := newAuthTestServer(t)

	challengeRecorder := httptest.NewRecorder()
	api.httpServer.Handler.ServeHTTP(challengeRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/auth/captcha", nil))
	var envelope map[string]any
	if err := json.Unmarshal(challengeRecorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	data, _ := envelope["data"].(map[string]any)
	captchaID, _ := data["captcha_id"].(string)
	var bindingCookie *http.Cookie
	for _, cookie := range challengeRecorder.Result().Cookies() {
		if cookie.Name == captchaBindingCookie {
			bindingCookie = cookie
		}
	}
	body := strings.NewReader("{\"username\":\"unknown-user\",\"password\":\"bad-password\",\"captcha_id\":\"" + captchaID + "\",\"captcha_answer\":\"WRONG\"}")
	loginRequest := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", body)
	loginRequest.Header.Set("Content-Type", "application/json")
	loginRequest.AddCookie(bindingCookie)
	loginResponse := httptest.NewRecorder()
	api.httpServer.Handler.ServeHTTP(loginResponse, loginRequest)
	if loginResponse.Code != http.StatusUnauthorized {
		t.Fatalf("login status = %d, want %d: %s", loginResponse.Code, http.StatusUnauthorized, loginResponse.Body.String())
	}
	if !strings.Contains(loginResponse.Body.String(), "AUTH_INVALID_CREDENTIALS") ||
		strings.Contains(loginResponse.Body.String(), "unknown-user") {
		t.Fatalf("login failure leaks account information: %s", loginResponse.Body.String())
	}
}


type runtimeRouteRepositoryStub struct {
	runtime.Repository
	runErr error
	snapshotCalled bool
}

func (s *runtimeRouteRepositoryStub) GetRun(_ context.Context, _ string, projectID, runID string) (runtime.RuntimeRun, error) {
	if s.runErr != nil { return runtime.RuntimeRun{}, s.runErr }
	return runtime.RuntimeRun{ID:runID, ProjectID:projectID}, nil
}

func (s *runtimeRouteRepositoryStub) GetRunExecutionSnapshot(_ context.Context, projectID, runID string) (runtime.RuntimeExecutionSnapshot, error) {
	s.snapshotCalled = true
	return runtime.RuntimeExecutionSnapshot{RunID:runID}, nil
}

func TestRuntimeExecutionRouteRequiresAuthenticatedSession(t *testing.T) {
	t.Parallel()
	repository := &authRepositoryStub{}
	service, err := auth.NewService(repository, auth.ServiceConfig{
		HMACKey:            []byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL:         2 * time.Minute,
		CaptchaMaxAttempts: 5,
		SessionTTL:         12 * time.Hour,
		SessionIdleTimeout: 30 * time.Minute,
	})
	if err != nil {
		t.Fatalf("create authentication service: %v", err)
	}
	api := NewWithDependencies(testConfig(), BuildInfo{Version: "test"}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		Dependencies{Authentication: service, Runtime: &runtimeRouteRepositoryStub{}},
	)

	for _, test := range []struct {
		name       string
		cookie     *http.Cookie
	}{
		{name: "missing session"},
		{name: "expired session", cookie: &http.Cookie{Name: sessionCookieName, Value: "expired-session-token"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/api/v1/projects/project-1/runs/run-1/execution", nil)
			if test.cookie != nil {
				request.AddCookie(test.cookie)
			}
			api.httpServer.Handler.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("Runtime execution route status = %d, want %d: %s", recorder.Code, http.StatusUnauthorized, recorder.Body.String())
			}
			if !strings.Contains(recorder.Body.String(), "AUTH_SESSION_EXPIRED") {
				t.Fatalf("Runtime execution route returned unexpected error: %s", recorder.Body.String())
			}
		})
	}
}

func TestRuntimeExecutionRouteAuthorizesRunBeforeReadingSnapshot(t *testing.T) {
	t.Parallel()
	authRepo := &authRepositoryStub{session:&auth.SessionRecord{
		ID:"11111111-1111-4111-8111-111111111111", UserID:"user-1", Status:"ACTIVE",
		CSRFTokenHash:make([]byte,32), ExpiresAt:time.Now().Add(time.Hour),
	}}
	authentication, err := auth.NewService(authRepo, auth.ServiceConfig{
		HMACKey:[]byte("test-auth-hmac-secret-key-minimum-32-bytes"),
		CaptchaTTL:2*time.Minute, CaptchaMaxAttempts:5,
		SessionTTL:12*time.Hour, SessionIdleTimeout:30*time.Minute,
	})
	if err != nil { t.Fatal(err) }
	runtimeRepo := &runtimeRouteRepositoryStub{}
	api := NewWithDependencies(testConfig(), BuildInfo{Version:"test"}, slog.New(slog.NewTextHandler(io.Discard,nil)),
		Dependencies{Authentication:authentication, Runtime:runtimeRepo})

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/projects/project-1/runs/run-1/execution", nil)
	request.AddCookie(&http.Cookie{Name:sessionCookieName, Value:"valid-session-token"})
	api.httpServer.Handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("authorized execution snapshot status=%d, body=%s",recorder.Code,recorder.Body.String()) }
	if !runtimeRepo.snapshotCalled { t.Fatal("authorized Runtime execution snapshot was not queried") }
	if !strings.Contains(recorder.Body.String(), `"run_id":"run-1"`) { t.Fatalf("execution snapshot response omitted Run identity: %s",recorder.Body.String()) }

	forbiddenRepo := &runtimeRouteRepositoryStub{runErr:runtime.ErrRunNotFound}
	forbiddenAPI := NewWithDependencies(testConfig(), BuildInfo{Version:"test"}, slog.New(slog.NewTextHandler(io.Discard,nil)),
		Dependencies{Authentication:authentication, Runtime:forbiddenRepo})
	forbiddenRecorder := httptest.NewRecorder()
	forbiddenRequest := httptest.NewRequest(http.MethodGet, "/api/v1/projects/project-1/runs/foreign-run/execution", nil)
	forbiddenRequest.AddCookie(&http.Cookie{Name:sessionCookieName, Value:"valid-session-token"})
	forbiddenAPI.httpServer.Handler.ServeHTTP(forbiddenRecorder, forbiddenRequest)
	if forbiddenRecorder.Code != http.StatusNotFound { t.Fatalf("inaccessible Run status=%d, want 404: %s",forbiddenRecorder.Code,forbiddenRecorder.Body.String()) }
	if forbiddenRepo.snapshotCalled { t.Fatal("execution snapshot was queried before Run/project authorization succeeded") }
}
