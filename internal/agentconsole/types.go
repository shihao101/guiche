package agentconsole

import (
	"context"
	"time"

	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/runtime"
)

type Conversation struct {
	ID            string         `json:"id"`
	OwnerUserID   string         `json:"owner_user_id,omitempty"`
	WorkspaceID   string         `json:"workspace_id"`
	ProjectID     string         `json:"project_id"`
	EngagementID  string         `json:"engagement_id"`
	Title         string         `json:"title"`
	Status        string         `json:"status"`
	ModelPreference map[string]any `json:"model_preference"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	LastMessageAt *time.Time     `json:"last_message_at,omitempty"`
}

type Message struct {
	ID             string         `json:"id"`
	ConversationID string         `json:"conversation_id"`
	Role           string         `json:"role"`
	Content        string         `json:"content"`
	ContentType    string         `json:"content_type"`
	Metadata       map[string]any `json:"metadata"`
	CreatedAt      time.Time      `json:"created_at"`
}

type Turn struct {
	ID             string         `json:"id"`
	ConversationID string         `json:"conversation_id"`
	ProjectID      string         `json:"project_id"`
	EngagementID   string         `json:"engagement_id"`
	Status         string         `json:"status"`
	InstructionSummary string     `json:"instruction_summary"`
	PlanSummary    map[string]any `json:"plan_summary"`
	RuntimeRunID  string         `json:"runtime_run_id,omitempty"`
	RuntimeStatus string         `json:"runtime_status,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	StartedAt      *time.Time     `json:"started_at,omitempty"`
	CompletedAt    *time.Time     `json:"completed_at,omitempty"`
}

type AgentDispatch struct {
	ID             string     `json:"id"`
	CommandTurnID  string     `json:"command_turn_id"`
	AgentExecutionID string   `json:"agent_execution_id"`
	AgentType      string     `json:"agent_type"`
	AgentName      string     `json:"agent_name"`
	AssignedObjective string  `json:"assigned_objective"`
	Status         string     `json:"status"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
	ParentAgentExecutionID string `json:"parent_agent_execution_id,omitempty"`
	ResumesAgentExecutionID string `json:"resumes_agent_execution_id,omitempty"`
	DelegationID string `json:"delegation_id,omitempty"`
	Depth int `json:"depth"`
}

type TurnEvent struct {
	ID             string         `json:"id"`
	ConversationID string         `json:"conversation_id"`
	CommandTurnID  string         `json:"command_turn_id"`
	EventType      string         `json:"event_type"`
	Sequence       int64          `json:"sequence"`
	Payload        map[string]any `json:"payload"`
	OccurredAt     time.Time      `json:"occurred_at"`
	PersistedAt    time.Time      `json:"persisted_at"`
}

type CreateConversationInput struct {
	WorkspaceID  string
	ProjectID    string
	EngagementID string
	Title        string
	ModelPreference map[string]any
}

type SendMessageInput struct {
	ConversationID string
	Content         string
	IdempotencyKey  string
}

type CreatedTurn struct {
	Message Message
	Turn    Turn
	RuntimeRunID string
	RuntimeStatus string
}

type Repository interface {
	CreateConversation(ctx context.Context, ownerUserID string, input CreateConversationInput) (Conversation, error)
	ListConversations(ctx context.Context, ownerUserID string, projectID string, limit int) ([]Conversation, error)
	GetConversation(ctx context.Context, ownerUserID, conversationID string) (Conversation, error)
	UpdateConversationTitle(ctx context.Context, ownerUserID, conversationID, title string) (Conversation, error)
	DeleteConversation(ctx context.Context, ownerUserID, conversationID string) error
	ListMessages(ctx context.Context, ownerUserID, conversationID string, limit int) ([]Message, error)
	CreateUserMessageTurn(ctx context.Context, ownerUserID string, input SendMessageInput) (Message, Turn, error)
	MarkTurnFailed(ctx context.Context, ownerUserID, turnID, reason string) error
	ListTurns(ctx context.Context, ownerUserID, conversationID string, limit int) ([]Turn, error)
	GetTurn(ctx context.Context, ownerUserID, conversationID, turnID string) (Turn, error)
	ListAgentDispatches(ctx context.Context, ownerUserID, conversationID, turnID string) ([]AgentDispatch, error)
	ListTurnEvents(ctx context.Context, ownerUserID, conversationID string, afterSequence int64, limit int) ([]TurnEvent, error)
}

type ProjectAuthorizer interface {
	CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error
	GetProject(ctx context.Context, userID, projectID string) (project.Project, error)
	ListEngagements(ctx context.Context, userID, projectID string) ([]project.Engagement, error)
}

type ManualRunStarter interface {
	StartManualConsoleRun(ctx context.Context, userID string, input runtime.StartManualConsoleRunInput) (runtime.RuntimeRun, error)
}

type ManualRun struct {
	ID string
	Status string
}
