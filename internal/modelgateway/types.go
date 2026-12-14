package modelgateway

import (
	"context"
	"time"
)

type Protocol string

const (
	ProtocolOpenAICompatible Protocol = "OPENAI_COMPATIBLE"
	ProtocolAnthropic        Protocol = "ANTHROPIC"
	ProtocolGemini           Protocol = "GEMINI"
	ProtocolOllama           Protocol = "OLLAMA"
)

type Provider struct {
	ID                   string     `json:"id"`
	Name                 string     `json:"name"`
	Protocol             Protocol   `json:"protocol"`
	BaseURL              string     `json:"base_url"`
	AuthMode             string     `json:"auth_mode"`
	Status               string     `json:"status"`
	CredentialPresent    bool       `json:"credential_present"`
	ConfigurationVersion int64      `json:"configuration_version"`
	LastTestedAt         *time.Time `json:"last_tested_at,omitempty"`
	LastTestStatus       string     `json:"last_test_status,omitempty"`
	CredentialCiphertext []byte     `json:"-"`
	EncryptionKeyVersion string     `json:"-"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}

type Model struct {
	ID                   string          `json:"id"`
	ProviderID           string          `json:"provider_id"`
	Name                 string          `json:"name"`
	DisplayName          string          `json:"display_name"`
	Capabilities         map[string]bool `json:"capabilities"`
	ContextWindow        int             `json:"context_window,omitempty"`
	MaxOutputTokens      int             `json:"max_output_tokens,omitempty"`
	RoutingPriority      int             `json:"routing_priority"`
	Enabled              bool            `json:"enabled"`
	CapabilitySource     string          `json:"capability_source"`
	CapabilityVerifiedAt *time.Time      `json:"capability_verified_at,omitempty"`
	CreatedAt            time.Time       `json:"created_at"`
	UpdatedAt            time.Time       `json:"updated_at"`
}

type ProviderInput struct {
	Name     string
	Protocol Protocol
	BaseURL  string
	APIKey   string
}

type ModelInput struct {
	ProviderID       string
	Name             string
	DisplayName      string
	Capabilities     map[string]bool
	ContextWindow    int
	MaxOutputTokens  int
	RoutingPriority  int
	Enabled          bool
	CapabilitySource string
}

type ModelReference struct {
	ProviderID string
	ModelID    string
}

type Message struct {
	Role    string
	Content string
}

type GenerateRequest struct {
	RequestID            string
	ProjectID            string
	RunID                string
	TurnID               string
	TaskID               string
	AgentExecutionID     string
	TaskProfile          string
	Model                ModelReference
	Messages             []Message
	Temperature          *float64
	MaxOutputTokens      int
	RequiredCapabilities []string
	Deadline             time.Time
}

type TokenUsage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	ProviderReported bool  `json:"provider_reported"`
	Estimated        bool  `json:"estimated"`
}

type GenerateResponse struct {
	RequestID         string        `json:"request_id"`
	InvocationID      string        `json:"invocation_id"`
	ProviderID        string        `json:"provider_id"`
	ModelID           string        `json:"model_id"`
	ProviderModelID   string        `json:"provider_model_id"`
	Content           string        `json:"content"`
	FinishReason      string        `json:"finish_reason"`
	ProviderRequestID string        `json:"provider_request_id,omitempty"`
	Usage             TokenUsage    `json:"usage"`
	Latency           time.Duration `json:"latency"`
}

type ProviderModel struct {
	ID              string          `json:"id"`
	DisplayName     string          `json:"display_name"`
	Capabilities    map[string]bool `json:"capabilities"`
	ContextWindow   int             `json:"context_window"`
	MaxOutputTokens int             `json:"max_output_tokens"`
}

type Adapter interface {
	ListModels(ctx context.Context, provider Provider, apiKey string) ([]ProviderModel, error)
	Generate(ctx context.Context, provider Provider, apiKey string, model string, request GenerateRequest) (GenerateResponse, error)
}

type Repository interface {
	CreateProvider(ctx context.Context, provider Provider) error
	ListProviders(ctx context.Context) ([]Provider, error)
	GetProvider(ctx context.Context, providerID string) (Provider, error)
	UpdateProvider(ctx context.Context, provider Provider) error
	DeleteProvider(ctx context.Context, providerID string) error
	RecordProviderTest(ctx context.Context, providerID, status string) error
	CreateModel(ctx context.Context, model Model) error
	ListModels(ctx context.Context, providerID string) ([]Model, error)
	GetModel(ctx context.Context, modelID string) (Model, error)
	UpdateModel(ctx context.Context, model Model) error
	DeleteModel(ctx context.Context, modelID string) error
	RecordInvocation(ctx context.Context, invocation InvocationRecord) error
	RecordUsage(ctx context.Context, usage UsageRecord) error
}

type InvocationRecord struct {
	ID               string
	RequestID        string
	ProjectID        string
	RunID            string
	TurnID           string
	TaskID           string
	AgentExecutionID string
	ProviderID       string
	ModelID          string
	TaskProfile      string
	Status           string
	StartedAt        time.Time
	FinishedAt       time.Time
	InputTokens      int64
	OutputTokens     int64
	TotalTokens      int64
	LatencyMillis    int64
	ErrorCode        string
	ErrorSummary     string
}

type UsageRecord struct {
	ID           string
	ProjectID    string
	RunID        string
	TurnID       string
	TaskID       string
	AgentRunID   string
	ModelID      string
	InputTokens  int64
	OutputTokens int64
	DurationMS   int64
	Status       string
}
