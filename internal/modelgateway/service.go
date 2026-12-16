package modelgateway

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrProviderNotFound    = errors.New("model provider not found")
	ErrModelNotFound       = errors.New("model configuration not found")
	ErrNoCapableModel      = errors.New("no enabled model satisfies required capabilities")
	ErrInvalidProvider     = errors.New("invalid model provider configuration")
	ErrInvalidModel        = errors.New("invalid model configuration")
	ErrProviderUnavailable = errors.New("model provider is unavailable")
)

type Service struct {
	repository Repository
	cipher     *CredentialCipher
	adapters   *AdapterRegistry
}

func NewService(repository Repository, encryptionKey []byte) (*Service, error) {
	if repository == nil {
		return nil, errors.New("model gateway repository is required")
	}
	credentialCipher, err := NewCredentialCipher(encryptionKey)
	if err != nil {
		return nil, err
	}
	return &Service{repository: repository, cipher: credentialCipher, adapters: NewAdapterRegistry()}, nil
}

func (s *Service) CreateProvider(ctx context.Context, input ProviderInput) (Provider, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.BaseURL = strings.TrimSpace(input.BaseURL)
	if input.Name == "" || len(input.Name) > 120 {
		return Provider{}, ErrInvalidProvider
	}
	if _, err := ValidateBaseURL(input.Protocol, input.BaseURL); err != nil {
		return Provider{}, fmt.Errorf("%w: %v", ErrInvalidProvider, err)
	}
	if input.Protocol != ProtocolOllama && strings.TrimSpace(input.APIKey) == "" {
		return Provider{}, fmt.Errorf("%w: API key is required for this protocol", ErrInvalidProvider)
	}
	id, err := identity.NewUUID()
	if err != nil {
		return Provider{}, err
	}
	var ciphertext []byte
	keyVersion := ""
	authMode := "NONE"
	if input.APIKey != "" {
		ciphertext, err = s.cipher.Encrypt(id, input.APIKey)
		if err != nil {
			return Provider{}, err
		}
		keyVersion = EncryptionKeyVersion
		authMode = "API_KEY"
	}
	item := Provider{ID: id, Name: input.Name, Protocol: input.Protocol, BaseURL: input.BaseURL,
		AuthMode: authMode, Status: "ACTIVE", CredentialPresent: len(ciphertext) > 0,
		CredentialCiphertext: ciphertext, EncryptionKeyVersion: keyVersion}
	if err := s.repository.CreateProvider(ctx, item); err != nil {
		return Provider{}, err
	}
	return s.GetProvider(ctx, id)
}

func (s *Service) ListProviders(ctx context.Context) ([]Provider, error) {
	items, err := s.repository.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	for index := range items {
		items[index].CredentialCiphertext = nil
	}
	return items, nil
}

func (s *Service) GetProvider(ctx context.Context, providerID string) (Provider, error) {
	item, err := s.repository.GetProvider(ctx, providerID)
	if err != nil {
		return Provider{}, err
	}
	item.CredentialCiphertext = nil
	return item, nil
}

func (s *Service) UpdateProvider(ctx context.Context, providerID string, input ProviderInput) (Provider, error) {
	current, err := s.repository.GetProvider(ctx, providerID)
	if err != nil {
		return Provider{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.BaseURL = strings.TrimSpace(input.BaseURL)
	if input.Name == "" || len(input.Name) > 120 {
		return Provider{}, ErrInvalidProvider
	}
	if _, err := ValidateBaseURL(input.Protocol, input.BaseURL); err != nil {
		return Provider{}, fmt.Errorf("%w: %v", ErrInvalidProvider, err)
	}
	if input.Protocol != ProtocolOllama && strings.TrimSpace(input.APIKey) == "" && !current.CredentialPresent {
		return Provider{}, fmt.Errorf("%w: API key is required for this protocol", ErrInvalidProvider)
	}
	current.Name, current.Protocol, current.BaseURL = input.Name, input.Protocol, input.BaseURL
	if input.APIKey != "" {
		ciphertext, err := s.cipher.Encrypt(providerID, input.APIKey)
		if err != nil {
			return Provider{}, err
		}
		current.CredentialCiphertext = ciphertext
		current.EncryptionKeyVersion = EncryptionKeyVersion
		current.AuthMode = "API_KEY"
	}
	if input.Protocol == ProtocolOllama && input.APIKey == "" && !current.CredentialPresent {
		current.AuthMode = "NONE"
	}
	if err := s.repository.UpdateProvider(ctx, current); err != nil {
		return Provider{}, err
	}
	return s.GetProvider(ctx, providerID)
}

func (s *Service) DeleteProvider(ctx context.Context, providerID string) error {
	return s.repository.DeleteProvider(ctx, providerID)
}

func (s *Service) DiscoverModels(ctx context.Context, providerID string) ([]ProviderModel, error) {
	provider, err := s.repository.GetProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	apiKey, err := s.decryptCredential(provider)
	if err != nil {
		return nil, err
	}
	adapter, err := s.adapters.Get(provider.Protocol)
	if err != nil {
		return nil, err
	}
	models, callErr := adapter.ListModels(ctx, provider, apiKey)
	status := "SUCCESS"
	if callErr != nil {
		status = "FAILED"
	}
	if recordErr := s.repository.RecordProviderTest(ctx, providerID, status); recordErr != nil {
		return nil, fmt.Errorf("record provider test result: %w", recordErr)
	}
	if callErr != nil {
		return nil, callErr
	}
	return models, nil
}

func (s *Service) TestProvider(ctx context.Context, providerID string) (ProviderTestResult, error) {
	started := time.Now()
	models, err := s.DiscoverModels(ctx, providerID)
	result := ProviderTestResult{
		ProviderID: providerID, TestedAt: time.Now().UTC(),
		Latency: time.Since(started), ModelCount: len(models),
		Models: models, Status: "SUCCESS",
	}
	if err != nil {
		result.Status = "FAILED"
		result.ErrorCategory = "PROVIDER_UNAVAILABLE"
		var providerErr *ProviderHTTPError
		if errors.As(err, &providerErr) {
			result.ErrorCategory = providerErr.Category
		}
		return result, err
	}
	return result, nil
}

func (s *Service) CreateModel(ctx context.Context, input ModelInput) (Model, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if input.ProviderID == "" || input.Name == "" || input.DisplayName == "" ||
		len(input.Name) > 240 || len(input.DisplayName) > 160 ||
		input.ContextWindow < 0 || input.MaxOutputTokens < 0 || input.RoutingPriority < 0 || input.RoutingPriority > 100 {
		return Model{}, ErrInvalidModel
	}
	if input.CapabilitySource == "" {
		input.CapabilitySource = "ADMIN_DECLARED"
	}
	switch input.CapabilitySource {
	case "ADMIN_DECLARED", "PROVIDER_METADATA":
	default:
		return Model{}, ErrInvalidModel
	}
	if input.Capabilities == nil {
		input.Capabilities = map[string]bool{}
	}
	for key := range input.Capabilities {
		switch key {
		case "TEXT_INPUT", "TEXT_OUTPUT", "IMAGE_INPUT", "FILE_INPUT", "TOOL_CALLING",
			"PARALLEL_TOOL_CALLING", "STRUCTURED_OUTPUT", "STRICT_SCHEMA", "STREAMING",
			"USAGE_REPORTING", "REASONING_CONTROL", "LONG_CONTEXT", "JSON_MODE":
		default:
			return Model{}, ErrInvalidModel
		}
	}
	if _, err := s.repository.GetProvider(ctx, input.ProviderID); err != nil {
		return Model{}, err
	}
	id, err := identity.NewUUID()
	if err != nil {
		return Model{}, err
	}
	item := Model{ID: id, ProviderID: input.ProviderID, Name: input.Name, DisplayName: input.DisplayName,
		Capabilities: input.Capabilities, ContextWindow: input.ContextWindow, MaxOutputTokens: input.MaxOutputTokens,
		RoutingPriority: input.RoutingPriority, Enabled: input.Enabled, CapabilitySource: input.CapabilitySource}
	if err := s.repository.CreateModel(ctx, item); err != nil {
		return Model{}, err
	}
	return s.repository.GetModel(ctx, id)
}

func (s *Service) ListModels(ctx context.Context, providerID string) ([]Model, error) {
	return s.repository.ListModels(ctx, providerID)
}

func (s *Service) SelectModel(ctx context.Context, required []string) (Model, error) {
	models, err := s.repository.ListModels(ctx, "")
	if err != nil {
		return Model{}, err
	}
	candidates := make([]Model, 0)
	for _, model := range models {
		if !model.Enabled {
			continue
		}
		provider, err := s.repository.GetProvider(ctx, model.ProviderID)
		if err != nil || provider.Status != "ACTIVE" {
			continue
		}
		matches := true
		for _, capability := range required {
			if !model.Capabilities[capability] {
				matches = false
				break
			}
		}
		if matches {
			candidates = append(candidates, model)
		}
	}
	if len(candidates) == 0 {
		return Model{}, ErrNoCapableModel
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].RoutingPriority != candidates[j].RoutingPriority {
			return candidates[i].RoutingPriority > candidates[j].RoutingPriority
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates[0], nil
}

func (s *Service) Generate(ctx context.Context, request GenerateRequest) (GenerateResponse, error) {
	if err := validateGenerateRequest(request); err != nil {
		return GenerateResponse{}, err
	}
	model, err := s.repository.GetModel(ctx, request.Model.ModelID)
	if err != nil {
		return GenerateResponse{}, err
	}
	if model.ProviderID != request.Model.ProviderID {
		return GenerateResponse{}, ErrModelNotFound
	}
	if !model.Enabled {
		return GenerateResponse{}, ErrProviderUnavailable
	}
	// A configured model capability is the provider's actual output ceiling,
	// not an application-wide hidden budget. Apply it only when the model has
	// declared one; otherwise preserve an explicit per-call budget or zero.
	if model.MaxOutputTokens > 0 && (request.MaxOutputTokens <= 0 || request.MaxOutputTokens > model.MaxOutputTokens) {
		request.MaxOutputTokens = model.MaxOutputTokens
	}
	requiredCapabilities := make(map[string]struct{}, len(request.RequiredCapabilities)+2)
	requiredCapabilities["TEXT_INPUT"] = struct{}{}
	requiredCapabilities["TEXT_OUTPUT"] = struct{}{}
	for _, capability := range request.RequiredCapabilities {
		requiredCapabilities[capability] = struct{}{}
	}
	for capability := range requiredCapabilities {
		if !model.Capabilities[capability] {
			return GenerateResponse{}, ErrNoCapableModel
		}
	}
	provider, err := s.repository.GetProvider(ctx, model.ProviderID)
	if err != nil {
		return GenerateResponse{}, err
	}
	if provider.Status != "ACTIVE" {
		return GenerateResponse{}, ErrProviderUnavailable
	}
	apiKey, err := s.decryptCredential(provider)
	if err != nil {
		return GenerateResponse{}, err
	}
	adapter, err := s.adapters.Get(provider.Protocol)
	if err != nil {
		return GenerateResponse{}, err
	}

	started := time.Now().UTC()
	response, callErr := adapter.Generate(ctx, provider, apiKey, model.Name, request)
	finished := time.Now().UTC()
	invocationID, idErr := identity.NewUUID()
	if idErr != nil {
		return GenerateResponse{}, idErr
	}
	record := InvocationRecord{ID: invocationID, RequestID: request.RequestID, ProjectID: request.ProjectID,
		ProviderID: provider.ID, ModelID: model.ID, TaskProfile: request.TaskProfile,
		RunID: request.RunID, TurnID: request.TurnID, TaskID: request.TaskID, AgentExecutionID: request.AgentExecutionID,
		StartedAt: started, FinishedAt: finished, LatencyMillis: time.Since(started).Milliseconds()}
	if callErr != nil {
		record.Status, record.ErrorCode, record.ErrorSummary = "FAILED", "MODEL_CALL_FAILED", callErr.Error()
		if err := s.repository.RecordInvocation(ctx, record); err != nil {
			return GenerateResponse{}, fmt.Errorf("record failed model invocation: %w", err)
		}
		return GenerateResponse{}, callErr
	}
	record.Status = "COMPLETED"
	record.InputTokens, record.OutputTokens, record.TotalTokens = response.Usage.InputTokens, response.Usage.OutputTokens, response.Usage.TotalTokens
	if err := s.repository.RecordInvocation(ctx, record); err != nil {
		return GenerateResponse{}, fmt.Errorf("record model invocation: %w", err)
	}
	if err := s.repository.RecordUsage(ctx, UsageRecord{ProjectID: request.ProjectID, ModelID: model.ID,
		RunID: request.RunID, TurnID: request.TurnID, TaskID: request.TaskID, AgentRunID: request.AgentExecutionID,
		InputTokens: response.Usage.InputTokens, OutputTokens: response.Usage.OutputTokens,
		DurationMS: response.Latency.Milliseconds(), Status: "SUCCESS"}); err != nil {
		return GenerateResponse{}, fmt.Errorf("record model usage: %w", err)
	}
	response.InvocationID = invocationID
	return response, nil
}

func (s *Service) decryptCredential(provider Provider) (string, error) {
	if !provider.CredentialPresent {
		if provider.Protocol == ProtocolOllama {
			return "", nil
		}
		return "", ErrProviderUnavailable
	}
	if provider.EncryptionKeyVersion != EncryptionKeyVersion {
		return "", errors.New("provider credential uses an unsupported encryption key version")
	}
	return s.cipher.Decrypt(provider.ID, provider.CredentialCiphertext)
}

type ProviderTestResult struct {
	ProviderID    string          `json:"provider_id"`
	Status        string          `json:"status"`
	TestedAt      time.Time       `json:"tested_at"`
	Latency       time.Duration   `json:"latency"`
	ModelCount    int             `json:"model_count"`
	Models        []ProviderModel `json:"models"`
	ErrorCategory string          `json:"error_category,omitempty"`
}
