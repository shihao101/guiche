package assessment

import "time"

type EvidenceReference struct {
	ID             string \`json:"id"`
	Title          string \`json:"title"`
	SourceType     string \`json:"source_type"`
	ContentType    string \`json:"content_type"`
	ContentHash    string \`json:"content_hash"`
	SizeBytes      int64  \`json:"size_bytes"`
	IntegrityState string \`json:"integrity_state"`
	RedactionState string \`json:"redaction_state"`
}

type Finding struct {
	ID                 string              \`json:"id"`
	EngagementID       string              \`json:"engagement_id"`
	Title              string              \`json:"title"`
	Description        string              \`json:"description"`
	Domain             string              \`json:"domain"`
	Category           string              \`json:"category"`
	CWEID              string              \`json:"cwe_id,omitempty"`
	Severity           string              \`json:"severity"`
	Confidence         string              \`json:"confidence"`
	Status             string              \`json:"status"`
	AffectedAssets     []string            \`json:"affected_assets"`
	Reasoning          string              \`json:"reasoning"`
	Impact             string              \`json:"impact"`
	Remediation        string              \`json:"remediation"`
	JudgeModelID       *string             \`json:"judge_model_id,omitempty"`
	JudgePromptVersion string              \`json:"judge_prompt_version,omitempty"`
	ReviewedAt         *time.Time          \`json:"reviewed_at,omitempty"`
	Evidence           []EvidenceReference \`json:"evidence"`
	CreatedAt          time.Time           \`json:"created_at"`
	UpdatedAt          time.Time           \`json:"updated_at"`
}

type CoverageItem struct {
	ID                  string     \`json:"id"`
	EngagementID        string     \`json:"engagement_id"`
	AssetID             *string    \`json:"asset_id,omitempty"`
	Domain              string     \`json:"domain"`
	Category            string     \`json:"category"`
	TestDimension       string     \`json:"test_dimension"`
	TestCaseKey         string     \`json:"test_case_key"`
	Description         string     \`json:"description"`
	Priority            int        \`json:"priority"`
	Status              string     \`json:"status"`
	ApplicabilityReason string     \`json:"applicability_reason,omitempty"`
	BlockerReason       string     \`json:"blocker_reason,omitempty"`
	LatestTaskID        *string    \`json:"latest_task_id,omitempty"`
	LatestEvidenceID    *string    \`json:"latest_evidence_id,omitempty"`
	LastAssessedAt      *time.Time \`json:"last_assessed_at,omitempty"`
	UpdatedAt           time.Time  \`json:"updated_at"`
}

type CoverageSummary struct {
	Total          int            \`json:"total"`
	Assessed       int            \`json:"assessed"`
	Confirmed      int            \`json:"confirmed"`
	Candidates     int            \`json:"candidates"`
	NoIssue        int            \`json:"no_issue"`
	Blocked        int            \`json:"blocked"`
	NotTested      int            \`json:"not_tested"`
	NotApplicable  int            \`json:"not_applicable"`
	NotAssessed    int            \`json:"not_assessed"`
	ByStatus       map[string]int \`json:"by_status"`
	CompletionRate float64        \`json:"completion_rate"`
}

type CoverageResult struct {
	Items   []CoverageItem  \`json:"items"`
	Summary CoverageSummary \`json:"summary"`
}
