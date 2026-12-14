package runtime

import "context"

type Repository interface {
	StartUserRun(ctx context.Context, userID string, input StartRunInput) (RuntimeRun, error)
	StartManualConsoleRun(ctx context.Context, userID string, input StartManualConsoleRunInput) (RuntimeRun, error)
	GetRun(ctx context.Context, userID, projectID, runID string) (RuntimeRun, error)
	ClaimNextRun(ctx context.Context, workerID string, leaseTTLSeconds int) (*RunLease, error)
	HeartbeatRun(ctx context.Context, lease RunLease, leaseTTLSeconds int) (RunLease, error)
	ReleaseRunLease(ctx context.Context, lease RunLease) error
	ClaimNextTask(ctx context.Context, workerID string, leaseTTLSeconds int) (*TaskLease, error)
	HeartbeatTask(ctx context.Context, lease TaskLease, leaseTTLSeconds int) (TaskLease, error)
	GetAgentTaskContext(ctx context.Context, lease TaskLease) (AgentTaskContext, error)
	CompleteTask(ctx context.Context, lease TaskLease, output TaskExecutionOutput) error
	FailTask(ctx context.Context, lease TaskLease, errorCode, errorSummary string) error
	GetPlanningContext(ctx context.Context, lease RunLease) (PlanningContext, error)
	ValidatePlanProposal(ctx context.Context, context PlanningContext, proposal PlanProposal) error
	SavePlan(ctx context.Context, lease RunLease, proposal PlanProposal) (PlanRevision, []PlannedTask, error)
	TransitionRun(ctx context.Context, lease RunLease, next RunStatus, errorCode, errorSummary string) error
	ReserveBudget(ctx context.Context, runtimeRunID, projectID, resourceType string, amount int64, idempotencyKey string) (BudgetReservation, error)
	CommitBudget(ctx context.Context, reservationID string, actualAmount int64) error
	ReleaseBudget(ctx context.Context, reservationID string) error
}

type ModelClient interface {
	SelectModel(ctx context.Context, requiredCapabilities []string) (ModelReference, error)
	Generate(ctx context.Context, request ModelRequest) (ModelResponse, error)
}

type ModelReference struct {
	ProviderID string
	ModelID    string
}

type ModelMessage struct {
	Role    string
	Content string
}

type ModelRequest struct {
	RequestID            string
	ProjectID            string
	RunID                string
	TurnID               string
	TaskID               string
	AgentExecutionID     string
	TaskProfile          string
	Model                ModelReference
	Messages             []ModelMessage
	MaxOutputTokens      int
	RequiredCapabilities []string
}

type ModelResponse struct {
	RequestID    string
	InvocationID string
	Content      string
	InputTokens  int64
	OutputTokens int64
}

type CapabilityDefinition struct {
	Key         string
	Domain      string
	EffectClass string
	RiskClass   string
}

type AgentDefinition struct {
	Name        string
	Domain      string
	Version     string
	Description string
	Enabled     bool
}
