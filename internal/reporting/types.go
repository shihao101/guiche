package reporting

import "time"

type Format string

const (
	FormatMarkdown Format = "MARKDOWN"
	FormatHTML     Format = "HTML"
	FormatPDF      Format = "PDF"
	FormatDOCX     Format = "DOCX"
)

type ReportType string

const (
	ReportProject       ReportType = "PROJECT_REPORT"
	ReportEngagement    ReportType = "ENGAGEMENT_REPORT"
	ReportTechnical     ReportType = "TECHNICAL_REPORT"
	ReportVulnerability ReportType = "VULNERABILITY_SUMMARY"
	ReportCoverage      ReportType = "COVERAGE_REPORT"
)

type Report struct {
	ID               string     `json:"id"`
	ProjectID        string     `json:"project_id"`
	EngagementID     *string    `json:"engagement_id,omitempty"`
	ReportType       ReportType `json:"report_type"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	Language         string     `json:"language"`
	Status           string     `json:"status"`
	CurrentVersionID *string    `json:"current_version_id,omitempty"`
	CreatedBy        string     `json:"created_by"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type ReportVersion struct {
	ID                 string         `json:"id"`
	ReportID           string         `json:"report_id"`
	ProjectID          string         `json:"project_id"`
	VersionNumber      int            `json:"version_number"`
	SnapshotID         *string        `json:"snapshot_id,omitempty"`
	Status             string         `json:"status"`
	ContentHash        string         `json:"content_hash,omitempty"`
	SourceManifestHash string         `json:"source_manifest_hash,omitempty"`
	FormatStatus       map[Format]string `json:"format_status"`
	CreatedAt          time.Time      `json:"created_at"`
	CompletedAt        *time.Time     `json:"completed_at,omitempty"`
	ChangeSummary      string         `json:"change_summary"`
}

type GenerationJob struct {
	ID              string         `json:"id"`
	ProjectID       string         `json:"project_id"`
	ReportID        string         `json:"report_id"`
	ReportVersionID string         `json:"report_version_id"`
	Status          string         `json:"status"`
	Stage           string         `json:"stage"`
	Progress        int            `json:"progress"`
	Formats         []Format       `json:"formats"`
	AttemptCount    int            `json:"attempt_count"`
	LastErrorCode   string         `json:"last_error_code,omitempty"`
	LastError       string         `json:"last_error_message,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	StartedAt       *time.Time     `json:"started_at,omitempty"`
	CompletedAt     *time.Time     `json:"completed_at,omitempty"`
}

type Artifact struct {
	ID              string    `json:"id"`
	ProjectID       string    `json:"project_id"`
	ReportID        string    `json:"report_id,omitempty"`
	ReportVersionID string    `json:"report_version_id,omitempty"`
	GenerationJobID string    `json:"generation_job_id,omitempty"`
	SnapshotID      string    `json:"snapshot_id,omitempty"`
	Format          Format    `json:"format"`
	Filename        string    `json:"filename"`
	MIMEType        string    `json:"mime_type"`
	SizeBytes       int64     `json:"size_bytes"`
	ContentHash     string    `json:"content_hash"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
	GeneratedAt     *time.Time `json:"generated_at,omitempty"`
}

type CreateReportInput struct {
	EngagementID *string    `json:"engagement_id"`
	ReportType   ReportType `json:"report_type"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Language     string     `json:"language"`
}

type GenerateInput struct {
	Formats        []Format
	IdempotencyKey string
	ChangeSummary  string
}

type ProjectSnapshot struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

type EngagementSnapshot struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	Status          string    `json:"status"`
	Domains         []string  `json:"domains"`
	AuthorizationID string    `json:"authorization_id,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type AuthorizationScopeSnapshot struct {
	TargetType  string `json:"target_type"`
	TargetValue string `json:"target_value"`
	Action      string `json:"action"`
}

type AssetSnapshot struct {
	ID                   string `json:"id"`
	AssetType            string `json:"asset_type"`
	Domain               string `json:"domain"`
	Name                 string `json:"name"`
	Identifier           string `json:"identifier"`
	AuthorizationStatus  string `json:"authorization_status"`
	Criticality          string `json:"criticality"`
	Status               string `json:"status"`
}

type EvidenceSnapshot struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	SourceType     string    `json:"source_type"`
	ContentType    string    `json:"content_type"`
	ContentHash    string    `json:"content_hash"`
	SizeBytes      int64     `json:"size_bytes"`
	IntegrityState string    `json:"integrity_state"`
	RedactionState string    `json:"redaction_state"`
	CollectedAt    time.Time `json:"collected_at"`
}

type FindingSnapshot struct {
	ID                string             `json:"id"`
	Title             string             `json:"title"`
	Description       string             `json:"description"`
	Domain            string             `json:"domain"`
	Category          string             `json:"category"`
	CWEID             string             `json:"cwe_id,omitempty"`
	Severity          string             `json:"severity"`
	Confidence        string             `json:"confidence"`
	Status            string             `json:"status"`
	AffectedAssets    []string           `json:"affected_assets"`
	Reasoning         string             `json:"reasoning"`
	Impact            string             `json:"impact"`
	Remediation       string             `json:"remediation"`
	Evidence          []EvidenceSnapshot `json:"evidence"`
	CreatedAt         time.Time          `json:"created_at"`
}

type CoverageSnapshot struct {
	ID                 string    `json:"id"`
	Domain             string    `json:"domain"`
	Category           string    `json:"category"`
	TestDimension      string    `json:"test_dimension"`
	Description        string    `json:"description"`
	Priority           int       `json:"priority"`
	Status             string    `json:"status"`
	ApplicabilityReason string   `json:"applicability_reason,omitempty"`
	BlockerReason      string    `json:"blocker_reason,omitempty"`
	LastAssessedAt     *time.Time `json:"last_assessed_at,omitempty"`
}

type TaskStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type ReportSnapshot struct {
	ID                 string                     `json:"id"`
	ProjectID          string                     `json:"project_id"`
	EngagementID       *string                    `json:"engagement_id,omitempty"`
	SourceProjectSeq   int64                      `json:"source_project_seq"`
	GeneratedAt        time.Time                  `json:"generated_at"`
	Report             Report                     `json:"report"`
	Project            ProjectSnapshot            `json:"project"`
	Engagement         *EngagementSnapshot        `json:"engagement,omitempty"`
	AuthorizationScope []AuthorizationScopeSnapshot `json:"authorization_scope"`
	Assets             []AssetSnapshot            `json:"assets"`
	Findings           []FindingSnapshot          `json:"findings"`
	Evidence           []EvidenceSnapshot          `json:"evidence"`
	Coverage           []CoverageSnapshot         `json:"coverage"`
	TaskSummary        []TaskStatusCount          `json:"task_summary"`
}

type CoverageSummary struct {
	Total          int            `json:"total"`
	ByStatus       map[string]int `json:"by_status"`
	CompletionRate float64        `json:"completion_rate"`
}

type ReportDocument struct {
	Snapshot           ReportSnapshot  `json:"snapshot"`
	CoverageSummary    CoverageSummary `json:"coverage_summary"`
	ConfirmedFindings  int             `json:"confirmed_findings"`
	CandidateFindings  int             `json:"candidate_findings"`
	Limitations        []string        `json:"limitations"`
}

type RenderedArtifact struct {
	Format   Format
	Filename string
	MIMEType string
	Content  []byte
	SHA256   string
}
