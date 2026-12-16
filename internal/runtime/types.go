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


type RuntimePlanRevisionSnapshot struct {
	ID string `json:"id"`
	RevisionNumber int `json:"revision_number"`
	PlanTitle string `json:"plan_title"`
	Objective string `json:"objective"`
	ReasoningSummary string `json:"reasoning_summary"`
	ChangeReason string `json:"change_reason"`
	ValidationStatus string `json:"validation_status"`
	CreatedAt time.Time `json:"created_at"`
}

type RuntimeTaskSnapshot struct {
	ID string `json:"id"`
	PlanRevisionID string `json:"plan_revision_id"`
	Title string `json:"title"`
	Description string `json:"description"`
	Domain string `json:"domain"`
	Status string `json:"status"`
	Priority int `json:"priority"`
	AgentRole string `json:"agent_role"`
	TargetRefs []string `json:"target_refs"`
	RequiredCapabilities []string `json:"required_capabilities"`
	CompletionCriteria []string `json:"completion_criteria"`
	AttemptCount int `json:"attempt_count"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
	CreatedAt time.Time `json:"created_at"`
	AgentExecutionCount int `json:"agent_execution_count"`
}

type RuntimeAgentStepSnapshot struct {
	StepNumber int `json:"step_number"`
	StepType string `json:"step_type"`
	Status string `json:"status"`
	ToolRunID string `json:"tool_run_id,omitempty"`
	ModelInvocationID string `json:"model_invocation_id,omitempty"`
	ErrorCode string `json:"error_code,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

type RuntimeCheckpointSnapshot struct {
	ID string `json:"id"`
	CheckpointNumber int64 `json:"checkpoint_number"`
	CheckpointType string `json:"checkpoint_type"`
	StateHash string `json:"state_hash"`
	CurrentTurn int `json:"current_turn"`
	CurrentStep int `json:"current_step"`
	CreatedAt time.Time `json:"created_at"`
}

type RuntimeAgentSnapshot struct {
	ID string `json:"id"`
	TaskID string `json:"task_id"`
	TaskTitle string `json:"task_title"`
	ProfileName string `json:"profile_name"`
	Status string `json:"status"`
	ParentAgentRunID string `json:"parent_agent_run_id,omitempty"`
	ResumesAgentRunID string `json:"resumes_agent_run_id,omitempty"`
	OutputSummary map[string]any `json:"output_summary"`
	ErrorCode string `json:"error_code,omitempty"`
	ErrorSummary string `json:"error_summary,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Steps []RuntimeAgentStepSnapshot `json:"steps"`
	Checkpoints []RuntimeCheckpointSnapshot `json:"checkpoints"`
	LatestCheckpoint *RuntimeCheckpointSnapshot `json:"latest_checkpoint,omitempty"`
}

type RuntimeDelegationSnapshot struct {
	ID string `json:"id"`
	ParentAgentRunID string `json:"parent_agent_run_id"`
	ChildAgentRunID string `json:"child_agent_run_id,omitempty"`
	ParentTaskID string `json:"parent_task_id"`
	ChildTaskID string `json:"child_task_id,omitempty"`
	ChildRole string `json:"child_role"`
	Depth int `json:"depth"`
	Status string `json:"status"`
	Objective string `json:"objective"`
	ResultSummary map[string]any `json:"result_summary"`
	CreatedAt time.Time `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

type RuntimeAgentMessageSnapshot struct {
	ID string `json:"id"`
	SenderAgentRunID string `json:"sender_agent_run_id"`
	SenderProfileName string `json:"sender_profile_name"`
	ReceiverAgentRunID string `json:"receiver_agent_run_id"`
	ReceiverProfileName string `json:"receiver_profile_name"`
	DelegationID string `json:"delegation_id,omitempty"`
	MessageType string `json:"message_type"`
	CorrelationID string `json:"correlation_id"`
	ContentSchema string `json:"content_schema"`
	Content map[string]any `json:"content"`
	TrustClassification map[string]any `json:"trust_classification"`
	Status string `json:"status"`
	Attempts int `json:"attempts"`
	CreatedAt time.Time `json:"created_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at,omitempty"`
	LastErrorCode string `json:"last_error_code,omitempty"`
	LastErrorSummary string `json:"last_error_summary,omitempty"`
}

type RuntimeToolRunSnapshot struct {
	ID string `json:"id"`
	TaskID string `json:"task_id"`
	AgentRunID string `json:"agent_run_id,omitempty"`
	ToolName string `json:"tool_name"`
	ToolVersion string `json:"tool_version"`
	CapabilityKey string `json:"capability_key"`
	TargetRefs []string `json:"target_refs"`
	InputSummary map[string]any `json:"input_summary"`
	ExecutionEnvironment map[string]any `json:"execution_environment"`
	Status string `json:"status"`
	ExitCode *int `json:"exit_code,omitempty"`
	OutputRef string `json:"output_ref,omitempty"`
	OutputHash string `json:"output_hash,omitempty"`
	DurationMS *int64 `json:"duration_ms,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type RuntimeEvidenceSnapshot struct {
	ID string `json:"id"`
	TaskID string `json:"task_id,omitempty"`
	SourceType string `json:"source_type"`
	SourceRef string `json:"source_ref"`
	Title string `json:"title"`
	Summary string `json:"summary"`
	ContentHash string `json:"content_hash"`
	ContentType string `json:"content_type"`
	SizeBytes int64 `json:"size_bytes"`
	IntegrityState string `json:"integrity_state"`
	RedactionState string `json:"redaction_state"`
	CollectedAt time.Time `json:"collected_at"`
}

type RuntimeFindingSnapshot struct {
	ID string `json:"id"`
	Title string `json:"title"`
	Domain string `json:"domain"`
	Severity string `json:"severity"`
	Confidence string `json:"confidence"`
	Status string `json:"status"`
	Reasoning string `json:"reasoning"`
	EvidenceIDs []string `json:"evidence_ids"`
	CreatedAt time.Time `json:"created_at"`
}

type RuntimeCoverageSnapshot struct {
	ID string `json:"id"`
	TaskID string `json:"task_id,omitempty"`
	EvidenceID string `json:"evidence_id,omitempty"`
	Domain string `json:"domain"`
	Category string `json:"category"`
	TestDimension string `json:"test_dimension"`
	Description string `json:"description"`
	Status string `json:"status"`
	BlockerReason string `json:"blocker_reason,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

type RuntimeExecutionSnapshot struct {
	RunID string `json:"run_id"`
	PlanRevisions []RuntimePlanRevisionSnapshot `json:"plan_revisions"`
	Tasks []RuntimeTaskSnapshot `json:"tasks"`
	Agents []RuntimeAgentSnapshot `json:"agents"`
	Delegations []RuntimeDelegationSnapshot `json:"delegations"`
	Messages []RuntimeAgentMessageSnapshot `json:"messages"`
	ToolRuns []RuntimeToolRunSnapshot `json:"tool_runs"`
	Evidence []RuntimeEvidenceSnapshot `json:"evidence"`
	Findings []RuntimeFindingSnapshot `json:"findings"`
	Coverage []RuntimeCoverageSnapshot `json:"coverage"`
}

type StartRunInput struct {
	ProjectID      string
	EngagementID   string
	Objective      string
	IdempotencyKey string
}

type StartManualConsoleRunInput struct {
	ControlTurnID string
	Objective string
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
	Run                    RuntimeRun
	TurnID                 string
	IsReplan               bool
	ReplanCount            int64
	EngagementName         string
	EngagementDescription  string
	Domains                []string
	AuthorizationID        string
	IncludedScopes         []AuthorizationTarget
	ExcludedScopes         []AuthorizationTarget
	PreviousPlans          []PlanHistorySummary
	PreviousTasks          []TaskPlanningSummary
	CoverageItems          []CoveragePlanningItem
	EvidenceSummaries      []EvidencePlanningSummary
	FindingSummaries       []FindingPlanningSummary
	AvailableAgentProfiles []AgentProfileDefinition
	AvailableCapabilities  []PlanningCapabilityDefinition
}

type PlanHistorySummary struct {
	RevisionNumber  int       `json:"revision_number"`
	PlanTitle       string    `json:"plan_title"`
	Objective       string    `json:"objective"`
	ReasoningSummary string   `json:"reasoning_summary"`
	ChangeReason    string    `json:"change_reason"`
	CreatedAt       time.Time `json:"created_at"`
}

type TaskPlanningSummary struct {
	ID            string         `json:"task_id"`
	Title         string         `json:"title"`
	Domain        string         `json:"domain"`
	Status        string         `json:"status"`
	ResultSummary map[string]any `json:"result_summary"`
}

type CoveragePlanningItem struct {
	ID               string `json:"coverage_id"`
	Domain           string `json:"domain"`
	TestDimension    string `json:"test_dimension"`
	TestCaseKey      string `json:"test_case_key"`
	Description      string `json:"description"`
	Status           string `json:"status"`
	BlockerReason    string `json:"blocker_reason,omitempty"`
	LatestTaskID     string `json:"latest_task_id,omitempty"`
}

type EvidencePlanningSummary struct {
	ID             string `json:"evidence_id"`
	TaskID         string `json:"task_id,omitempty"`
	SourceType     string `json:"source_type"`
	Title          string `json:"title"`
	Summary        string `json:"summary"`
	ContentHash    string `json:"content_hash"`
	IntegrityState string `json:"integrity_state"`
}

type FindingPlanningSummary struct {
	ID          string `json:"finding_id"`
	Title       string `json:"title"`
	Domain      string `json:"domain"`
	Severity    string `json:"severity"`
	Confidence  string `json:"confidence"`
	Status      string `json:"status"`
	Reasoning   string `json:"reasoning"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type AgentProfileDefinition struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Domain string `json:"domain"`
	Description string `json:"description"`
	Version string `json:"version"`
	RequestedCapabilities []string `json:"requested_capabilities"`
	BudgetDefaults map[string]int64 `json:"budget_defaults"`
	IsDynamic bool `json:"is_dynamic"`
}

type PlanningCapabilityDefinition struct {
	Key string `json:"key"`
	Name string `json:"name"`
	Description string `json:"description"`
	Version string `json:"version"`
	EffectClass string `json:"effect_class"`
	RiskClass string `json:"risk_class"`
	ToolKey string `json:"tool_key"`
	ToolCategory string `json:"tool_category"`
	ToolVersion string `json:"tool_version"`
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
	TemporaryID          string                 `json:"temp_id"`
	Title                string                 `json:"title"`
	Description          string                 `json:"description"`
	Domain               string                 `json:"domain"`
	TargetRefs           []string               `json:"target_refs"`
	Priority             string                 `json:"priority"`
	SuggestedAgentRole   string                 `json:"suggested_agent_role"`
	DynamicAgent         *AgentCreationProposal `json:"dynamic_agent,omitempty"`
	RequiredCapabilities []string               `json:"required_capabilities"`
	Dependencies         []string               `json:"dependencies"`
	CompletionCriteria   []string               `json:"completion_criteria"`
}

// AgentCreationProposal is untrusted model output. Go validates it against a
// registered base profile and the current Task before persisting a scoped copy.
type AgentCreationProposal struct {
	ProposedRole        string          `json:"proposed_role"`
	Objective           string          `json:"objective"`
	Domain              string          `json:"domain"`
	InputRequirements   []string        `json:"input_requirements"`
	RequiredCapabilities []string       `json:"required_capabilities"`
	ModelProfile        string          `json:"model_profile"`
	BudgetDefaults      map[string]int64 `json:"budget_defaults"`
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
	ParentTaskID         string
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

type TaskLease struct {
	TaskID               string
	ParentTaskID         string
	ParentAgentRunID     string
	ResumeFromAgentRunID string
	TaskType             string
	ProjectID            string
	RuntimeRunID         string
	EngagementID         string
	ControlTurnID        string
	OwnerUserID          string
	TaskTitle            string
	TaskDomain           string
	TaskRole             string
	TaskTargets          []string
	RequiredCapabilities []string
	AgentAllowedCapabilities []string
	AgentRunID           string
	AgentProfileID       string
	AgentBudget          AgentExecutionBudget
	WorkerID             string
	Token                string
	Generation           int64
	ExpiresAt            time.Time
}

type agentProfileSnapshot struct {
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	Version             string         `json:"version"`
	Description         string         `json:"description"`
	DynamicInstructions string         `json:"dynamic_instructions"`
	InputSchema         map[string]any `json:"input_schema"`
	OutputSchema        map[string]any `json:"output_schema"`
	BudgetDefaults      map[string]int64 `json:"budget_defaults"`
	IsDynamic           bool           `json:"is_dynamic"`
	BaseDefinitionVersion string       `json:"base_definition_version"`
	BaseDefinition      string         `json:"base_definition"`
	RequiredCapabilities []string      `json:"required_capabilities"`
	AllowedSkills       []string       `json:"allowed_skills"`
	ProposedRole        string         `json:"proposed_role"`
	Objective           string         `json:"objective"`
	InputRequirements   []string       `json:"input_requirements"`
}

type AgentProfileSnapshot struct {
	BaseDefinition       string         `json:"base_definition"`
	DefinitionVersion    string         `json:"definition_version"`
	ProposedRole         string         `json:"proposed_role"`
	Objective            string         `json:"objective"`
	InputRequirements    []string       `json:"input_requirements"`
	RequiredCapabilities []string       `json:"required_capabilities"`
	OutputSchema         map[string]any `json:"output_schema"`
}

type AgentTaskContext struct {
	Run                 RuntimeRun
	TurnID              string
	Task                PlannedTask
	OwnerUserID         string
	AuthorizationID     string
	AuthorizationScopes []AuthorizationTarget
	ExcludedScopes      []AuthorizationTarget
	AgentRunID          string
	AgentProfileID      string
	AgentProfileName    string
	AgentProfileVersion string
	AgentProfileDescription string
	AgentProfileInstructions string
	AgentInputSchema    map[string]any
	AgentOutputSchema   map[string]any
	AgentProfileSnapshot AgentProfileSnapshot
	AgentAllowedCapabilities []string
	AllowedSkills       []string
	ExecutionLimits     map[string]int64
	BudgetDefaults      map[string]int64
	AgentBudget         AgentExecutionBudget
	AvailableAgentRoles []AgentDelegationProfile
	RelatedAgentRuns []AgentRelatedRun
	InboxMessages []AgentMessage
	ResumeCheckpoint *AgentCheckpoint
}

type TaskExecutionOutput struct {
	Status          string             `json:"status"`
	Summary         string             `json:"summary"`
	Facts           []AgentFact        `json:"facts"`
	Hypotheses      []AgentFact        `json:"hypotheses"`
	Candidates      []FindingCandidate `json:"candidate_findings"`
	EvidenceIDs     []string           `json:"evidence_ids"`
	ModelInvocationIDs []string       `json:"model_invocation_ids"`
	ToolRunIDs      []string           `json:"tool_run_ids"`
	Coverage        []CoverageUpdate   `json:"coverage_updates"`
	Limitations     []string           `json:"limitations"`
	Recommendations []string           `json:"recommendations"`
}

type AgentFact struct {
	Statement   string   `json:"statement"`
	EvidenceIDs []string `json:"evidence_ids"`
	Confidence  string   `json:"confidence"`
}

type FindingCandidate struct {
	Title       string           `json:"title"`
	Domain      string           `json:"domain"`
	Category    string           `json:"category"`
	Severity    string           `json:"severity"`
	Confidence  string           `json:"confidence"`
	Description string           `json:"description"`
	Impact      string           `json:"impact"`
	Remediation string           `json:"remediation"`
	EvidenceIDs []string         `json:"evidence_ids"`
	JudgeResult *FindingJudgment `json:"judge_result,omitempty"`
}

type FindingJudgment struct {
	Decision     string   `json:"decision"`
	Reasoning    string   `json:"reasoning"`
	Severity     string   `json:"severity"`
	Confidence   string   `json:"confidence"`
	EvidenceIDs  []string `json:"evidence_ids"`
	ModelID      string   `json:"model_id"`
	PromptVersion string  `json:"prompt_version"`
}

type CoverageUpdate struct {
	Domain      string `json:"domain"`
	TestCaseKey string `json:"test_case_key"`
	Status      string `json:"status"`
	Reason      string `json:"reason"`
	EvidenceID  string `json:"evidence_id,omitempty"`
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
