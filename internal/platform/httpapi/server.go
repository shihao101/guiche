package httpapi

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/agentconsole"
	"github.com/shihao101/guiche/internal/assessment"
	"github.com/shihao101/guiche/internal/asset"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/memory"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/reporting"
	"github.com/shihao101/guiche/internal/runtime"
	"github.com/shihao101/guiche/internal/skillruntime"
	"github.com/shihao101/guiche/internal/tooldeployment"
	"github.com/shihao101/guiche/internal/toolgateway"
	"github.com/shihao101/guiche/internal/testidentity"
)

type BuildInfo struct {
	Version string
	BuildID string
}

type ReadinessCheck struct {
	Name  string
	Check func(context.Context) error
}

type Dependencies struct {
	Authentication *auth.Service
	Projects       *project.Service
	ModelGateway   *modelgateway.Service
	Runtime        runtime.Repository
	Evidence       *evidence.Service
	AgentConsole   *agentconsole.Service
	Activity       *activity.Service
	Assessment     *assessment.Service
	Assets         *asset.Service
	Reporting      *reporting.Service
	ToolGateway    *toolgateway.Service
	SkillAdmin     *skillruntime.Admin
	Memory         *memory.Service
	ToolDeployments *tooldeployment.Service
	TestIdentities *testidentity.Service
}

type Server struct {
	httpServer *http.Server
	logger     *slog.Logger
	build      BuildInfo
	checks     []ReadinessCheck
}

func New(cfg config.Config, build BuildInfo, logger *slog.Logger, checks ...ReadinessCheck) *Server {
	return NewWithDependencies(cfg, build, logger, Dependencies{}, checks...)
}

func NewWithDependencies(
	cfg config.Config,
	build BuildInfo,
	logger *slog.Logger,
	dependencies Dependencies,
	checks ...ReadinessCheck,
) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{
		logger: logger,
		build:  build,
		checks: append([]ReadinessCheck(nil), checks...),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", server.live)
	mux.HandleFunc("GET /health/ready", server.ready)
	mux.HandleFunc("GET /version", server.version)
	if dependencies.Authentication != nil {
		registerAuthRoutes(mux, dependencies.Authentication, cfg.CookieSecure, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil {
		registerProjectRoutes(mux, dependencies.Authentication, dependencies.Projects, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.TestIdentities != nil {
		registerTestIdentityRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.TestIdentities, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.Evidence != nil {
		registerEvidenceRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.Evidence, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.Memory != nil {
		registerMemoryRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.Memory, logger)
	}
	if dependencies.Authentication != nil && dependencies.ModelGateway != nil {
		registerModelAdminRoutes(mux, dependencies.Authentication, dependencies.ModelGateway, logger)
	}
	if dependencies.Authentication != nil && dependencies.Runtime != nil {
		registerRuntimeRoutes(mux, dependencies.Authentication, dependencies.Runtime, logger)
	}
	if dependencies.Authentication != nil && dependencies.Runtime != nil {
		registerWorkerAdminRoutes(mux, dependencies.Authentication, dependencies.Runtime, logger)
	}
	if dependencies.Authentication != nil && dependencies.ToolGateway != nil {
		registerToolAdminRoutes(mux, dependencies.Authentication, dependencies.ToolGateway, logger)
	}
	if dependencies.Authentication != nil && dependencies.ToolDeployments != nil {
		registerToolDeploymentRoutes(mux, dependencies.Authentication, dependencies.ToolDeployments, logger)
	}
	if dependencies.Authentication != nil && (dependencies.SkillAdmin != nil || dependencies.ToolGateway != nil) {
		registerManagedAdminRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.SkillAdmin, dependencies.ToolGateway, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.AgentConsole != nil {
		registerAgentConsoleRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.AgentConsole, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.Activity != nil {
		registerActivityRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.Activity, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.Assessment != nil {
		registerAssessmentRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.Assessment, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.Assets != nil {
		registerAssetRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.Assets, logger)
	}
	if dependencies.Authentication != nil && dependencies.Projects != nil && dependencies.Reporting != nil {
		registerReportingRoutes(mux, dependencies.Authentication, dependencies.Projects, dependencies.Reporting, logger)
	}

	server.httpServer = &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           server.middleware(mux),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
	return server
}

func (s *Server) ListenAndServe() error {
	err := s.httpServer.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Serve starts the HTTP server on an already-bound listener.
func (s *Server) Serve(listener net.Listener) error {
	err := s.httpServer.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "alive"})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if len(s.checks) == 0 {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "not_ready",
			"checks": []map[string]string{{"name": "dependencies", "status": "not_configured"}},
		})
		return
	}

	items := make([]map[string]string, 0, len(s.checks))
	allReady := true
	for _, check := range s.checks {
		if check.Name == "" || check.Check == nil {
			allReady = false
			items = append(items, map[string]string{"name": "invalid_check", "status": "unavailable"})
			continue
		}
		if err := check.Check(r.Context()); err != nil {
			allReady = false
			items = append(items, map[string]string{"name": check.Name, "status": "unavailable"})
			s.logger.WarnContext(r.Context(), "readiness dependency unavailable",
				slog.String("dependency", check.Name),
			)
			continue
		}
		items = append(items, map[string]string{"name": check.Name, "status": "ready"})
	}

	statusCode := http.StatusOK
	statusText := "ready"
	if !allReady {
		statusCode = http.StatusServiceUnavailable
		statusText = "not_ready"
	}
	writeJSON(w, statusCode, map[string]any{"status": statusText, "checks": items})
}

func (s *Server) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"service": "guiche-api",
		"version": s.build.Version,
		"buildId": s.build.BuildID,
	})
}

type requestIDKey struct{}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID, err := newRequestID()
		if err != nil {
			s.logger.Error("failed to generate request id", slog.Any("error", err))
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		ctx := context.WithValue(r.Context(), requestIDKey{}, requestID)
		r = r.WithContext(ctx)
		w.Header().Set("X-Request-ID", requestID)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")

		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		started := time.Now()
		defer func() {
			if recovered := recover(); recovered != nil {
				s.logger.ErrorContext(r.Context(), "HTTP handler panic",
					slog.String("request_id", requestID),
					slog.Any("panic", recovered),
					slog.String("stack", string(debug.Stack())),
				)
				if !recorder.wroteHeader {
					http.Error(recorder, "internal server error", http.StatusInternalServerError)
				}
			}
			s.logger.InfoContext(r.Context(), "HTTP request completed",
				slog.String("request_id", requestID),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", recorder.status),
				slog.Duration("duration", time.Since(started)),
			)
		}()
		next.ServeHTTP(recorder, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.status = status
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(data []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Flush preserves Server-Sent Events streaming through the HTTP middleware.
func (w *statusRecorder) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Hijack preserves WebSocket upgrade support through the HTTP middleware.
func (w *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *statusRecorder) Push(target string, options *http.PushOptions) error {
	pusher, ok := w.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return pusher.Push(target, options)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func newRequestID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := make([]byte, 32)
	hex.Encode(encoded, raw[:])
	return string(encoded), nil
}
