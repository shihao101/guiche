//go:build integration

package modelgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18ProviderVaultDiscoveryAndModelInvocation(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test service: %v", err)
	}
	defer adminPool.Close()
	schema := fmt.Sprintf("gq_model_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("create isolated database pool: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("apply PostgreSQL 18 migrations: %v", err)
	}

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "model-admin", "model-password-123")
	if err != nil {
		t.Fatalf("bootstrap administrator: %v", err)
	}

	projectStorage, err := project.NewStorageManager([]string{filepath.Join(t.TempDir(), "projects")})
	if err != nil {
		t.Fatalf("initialize project storage: %v", err)
	}
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	projectService, err := project.NewService(projectRepository, projectStorage)
	if err != nil {
		t.Fatal(err)
	}
	createdProject, err := projectService.CreateProject(ctx, admin.User.ID, project.CreateProjectInput{
		WorkspaceID: admin.WorkspaceID, Name: "Model Gateway Integration", Description: "real PostgreSQL model invocation",
	})
	if err != nil {
		t.Fatalf("create project required for usage attribution: %v", err)
	}

	repository, err := NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	key := []byte("0123456789abcdef0123456789abcdef")
	service, err := NewService(repository, key)
	if err != nil {
		t.Fatal(err)
	}

	securedProvider, err := service.CreateProvider(ctx, ProviderInput{
		Name: "External OpenAI-compatible provider", Protocol: ProtocolOpenAICompatible,
		BaseURL: "https://api.example.test/v1", APIKey: "credential-that-must-never-be-returned",
	})
	if err != nil {
		t.Fatalf("create encrypted provider: %v", err)
	}
	if !securedProvider.CredentialPresent || len(securedProvider.CredentialCiphertext) != 0 {
		t.Fatalf("provider API response contains unexpected credential fields: %+v", securedProvider)
	}
	storedProvider, err := repository.GetProvider(ctx, securedProvider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedProvider.CredentialCiphertext) == 0 || strings.Contains(string(storedProvider.CredentialCiphertext), "credential-that-must-never-be-returned") {
		t.Fatal("provider API key was not encrypted at rest")
	}
	cipher, err := NewCredentialCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := cipher.Decrypt(storedProvider.ID, storedProvider.CredentialCiphertext)
	if err != nil || decrypted != "credential-that-must-never-be-returned" {
		t.Fatalf("stored provider credential decrypt result = %q, error = %v", decrypted, err)
	}
	publicProviders, err := service.ListProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(publicProviders)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "credential-that-must-never-be-returned") {
		t.Fatal("provider list response leaked a plaintext credential")
	}

	ollamaServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"qwen-test:latest","model":"qwen-test:latest"}]}`))
		case "/api/chat":
			var request struct {
				Model  string `json:"model"`
				Stream bool   `json:"stream"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "invalid request", http.StatusBadRequest)
				return
			}
			if request.Model != "qwen-test:latest" || request.Stream {
				http.Error(w, "unexpected model request", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"model":"qwen-test:latest","message":{"content":"PostgreSQL-backed model response"},"done":true,"done_reason":"stop","prompt_eval_count":12,"eval_count":8}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ollamaServer.Close()

	localProvider, err := service.CreateProvider(ctx, ProviderInput{
		Name: "Local Ollama", Protocol: ProtocolOllama, BaseURL: ollamaServer.URL,
	})
	if err != nil {
		t.Fatalf("create local Ollama provider: %v", err)
	}
	testResult, err := service.TestProvider(ctx, localProvider.ID)
	if err != nil {
		t.Fatalf("test actual Ollama models endpoint: %v", err)
	}
	if testResult.Status != "SUCCESS" || testResult.ModelCount != 1 {
		t.Fatalf("unexpected provider test result: %+v", testResult)
	}
	if _, err := service.CreateModel(ctx, ModelInput{
		ProviderID: localProvider.ID, Name: "qwen-test:latest", DisplayName: "Qwen Integration Test",
		Capabilities:     map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true},
		CapabilitySource: "PROVIDER_METADATA", RoutingPriority: 80, Enabled: true,
	}); err != nil {
		t.Fatalf("register discovered model: %v", err)
	}

	registered, err := service.ListModels(ctx, localProvider.ID)
	if err != nil || len(registered) != 1 {
		t.Fatalf("list registered models: items=%+v err=%v", registered, err)
	}
	selected, err := service.SelectModel(ctx, []string{"TEXT_INPUT", "TEXT_OUTPUT"})
	if err != nil || selected.ID != registered[0].ID {
		t.Fatalf("capability model routing: selected=%+v err=%v", selected, err)
	}

	response, err := service.Generate(ctx, GenerateRequest{
		RequestID: "integration-model-request-0001", ProjectID: createdProject.ID,
		TaskProfile:          "GENERAL_ASSISTANT",
		Model:                ModelReference{ProviderID: localProvider.ID, ModelID: registered[0].ID},
		Messages:             []Message{{Role: "user", Content: "Return a brief integration test acknowledgement."}},
		RequiredCapabilities: []string{"TEXT_INPUT", "TEXT_OUTPUT"}, MaxOutputTokens: 64,
	})
	if err != nil {
		t.Fatalf("run real Ollama HTTP call and record audit: %v", err)
	}
	if response.Content != "PostgreSQL-backed model response" || !response.Usage.ProviderReported || response.Usage.TotalTokens != 20 {
		t.Fatalf("unexpected normalized model response: %+v", response)
	}

	var invocations, usages int64
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM llm_invocations WHERE request_id = $1 AND invocation_status = 'COMPLETED'", response.RequestID).Scan(&invocations); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM model_usage WHERE project_id = $1 AND model_config_id = $2 AND status = 'SUCCESS'", createdProject.ID, registered[0].ID).Scan(&usages); err != nil {
		t.Fatal(err)
	}
	if invocations != 1 || usages != 1 {
		t.Fatalf("model audit/usage rows = %d/%d, want 1/1", invocations, usages)
	}

	if _, err := service.CreateModel(ctx, ModelInput{
		ProviderID: localProvider.ID, Name: "forged-capability-model", DisplayName: "Forged",
		Capabilities:     map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true},
		CapabilitySource: "PROBED", RoutingPriority: 1, Enabled: true,
	}); !errors.Is(err, ErrInvalidModel) {
		t.Fatalf("administrator supplied PROBED provenance error = %v, want ErrInvalidModel", err)
	}

	if _, err := pool.Exec(ctx, "UPDATE model_providers SET status = 'DISABLED' WHERE id = $1", localProvider.ID); err != nil {
		t.Fatalf("disable test Provider: %v", err)
	}
	if _, err := service.TestProvider(ctx, localProvider.ID); err != nil {
		t.Fatalf("test intentionally disabled Provider: %v", err)
	}
	disabled, err := repository.GetProvider(ctx, localProvider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if disabled.Status != "DISABLED" {
		t.Fatalf("successful test unexpectedly re-enabled disabled Provider: status=%s", disabled.Status)
	}
}
