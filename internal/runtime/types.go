package runtime

import (
	"time"
)

type RunStatus string

const (
	RunCreated         RunStatus = "CREATED"
	RunQueued          RunStatus = "QUEUED"
	RunInitializing    RunStatus = "INITIALIZING"
	RunPlanning        RunStatus = "PLANNING"
	RunRunning         RunStatus = "RUNNING"
	RunWaitingApproval RunStatus = "WAITING_APPROVAL"
	RunWaitingUser     RunStatus = "WAITING_USER"
	RunPaused          RunStatus = "PAUSED"
	RunCancelling      RunStatus = "CANCELLING"
	RunSucceeded       RunStatus = "SUCCEEDED"
	RunFailed          RunStatus = "FAILED"
	RunCancelled       RunStatus = "CANCELLED"
	RunBudgetExhausted RunStatus = "BUDGET_EXHAUSTED"
)

type RuntimeRun struct {
	ID                    string           `json:"id"`
	ProjectID             string           `json:"project_id"`
	EngagementID          string           `json:"engagement_id"`
	OwnerUserID           string           `json:"owner_user_id"`
	SourceType            string           `json:"source_type"`
	Status                RunStatus        `json:"status"`
	Objective             string           `json:"objective"`
	CurrentPlanRevisionID string           `json:"current_plan_revision_id,omitempty"`
	BudgetPolicy          map[string]int64 `json:"budget_policy"`
	UsageSummary          map[string]int64 `json:"usage_summary"`
	CreatedAt             time.Time        `json:"created_at"`
	UpdatedAt             time.Time        `json:"updated_at"`
	StartedAt             *time.Time       `json:"started_at,omitempty"`
	CompletedAt           *time.Time       `json:"completed_at,omitempty"`
	LastErrorCode         string           `json:"last_error_code,omitempty"`
	LastErrorSummary      string           `json:"last_error_summary,omitempty"`
}

type StartRunInput struct {
	ProjectID      string
	EngagementID   string
	Objective      string
	IdempotencyKey string
}

type RunLease struct {
	Run        RuntimeRun
	WorkerID   string
	Token      string
	Generation int64
	ExpiresAt  time.Time
}

type PlanningContext struct {
	Run                   RuntimeRun
	TurnID                string
	EngagementName        string
	EngagementDescription string
	Domains               []string
	AuthorizationID       string
	IncludedScopes        []AuthorizationTarget
	ExcludedScopes        []AuthorizationTarget
}

type AuthorizationTarget struct {
	TargetType      string         `json:"target_type"`
	TargetValue     string         `json:"target_value"`
	NormalizedValue string         `json:"normalized_value"`
	Constraints     map[string]any `json:"constraints,omitempty"`
}

type PlanProposal struct {
	PlanTitle            string         `json:"plan_title"`
	Objective            string         `json:"objective"`
	ReasoningSummary     string         `json:"reasoning_summary"`
	Tasks                []TaskProposal `json:"tasks"`
	CoverageGoals        []string       `json:"coverage_goals"`
	BlockedQuestions     []string       `json:"blocked_questions"`
	CompletionConditions []string       `json:"completion_conditions"`
}

type TaskProposal struct {
	TemporaryID          string   `json:"temp_id"`
	Title                string   `json:"title"`
	Description          string   `json:"description"`
	Domain               string   `json:"domain"`
	TargetRefs           []string `json:"target_refs"`
	Priority             string   `json:"priority"`
	SuggestedAgentRole   string   `json:"suggested_agent_role"`
	RequiredCapabilities []string `json:"required_capabilities"`
	Dependencies         []string `json:"dependencies"`
	CompletionCriteria   []string `json:"completion_criteria"`
}

type PlanRevision struct {
	ID             string
	RuntimeRunID   string
	ProjectID      string
	TurnID         string
	RevisionNumber int
	ChangeReason   string
	Plan           PlanProposal
	CreatedAt      time.Time
}

type PlannedTask struct {
	ID                   string
	RuntimeRunID         string
	PlanRevisionID       string
	ProjectID            string
	EngagementID         string
	Title                string
	Description          string
	Domain               string
	TaskType             string
	Priority             int
	AgentRole            string
	RequiredCapabilities []string
	CompletionCriteria   []string
	Dependencies         []string
	TargetRefs           []string
}

type BudgetReservation struct {
	ID             string
	RuntimeRunID   string
	ProjectID      string
	ResourceType   string
	Amount         int64
	Status         string
	IdempotencyKey string
}

type BudgetLimit struct {
	ResourceType   string
	MaxAmount      int64
	UsedAmount     int64
	ReservedAmount int64
}
