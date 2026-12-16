package memory

import (
	"context"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/project"
)

type Record struct {
	ID              string         `json:"id"`
	ScopeType       string         `json:"scope_type"`
	ScopeID         string         `json:"scope_id,omitempty"`
	ProjectID       string         `json:"project_id,omitempty"`
	RuntimeRunID    string         `json:"runtime_run_id,omitempty"`
	TaskID          string         `json:"task_id,omitempty"`
	RuntimeTurnID   string         `json:"runtime_turn_id,omitempty"`
	MemoryType      string         `json:"memory_type"`
	Title           string         `json:"title"`
	Content         string         `json:"content"`
	SourceType      string         `json:"source_type"`
	SourceReference string         `json:"source_reference"`
	Confidence      float64        `json:"confidence"`
	TrustLevel      string         `json:"trust_level"`
	Status          string         `json:"status"`
	Version         int            `json:"version"`
	Metadata        map[string]any `json:"metadata"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	ValidUntil      *time.Time     `json:"valid_until,omitempty"`
}

type Relationship struct {
	ID string `json:"id"`
	ProjectID string `json:"project_id"`
	SourceMemoryID string `json:"source_memory_id"`
	SourceTitle string `json:"source_title"`
	TargetMemoryID string `json:"target_memory_id"`
	TargetTitle string `json:"target_title"`
	RelationshipType string `json:"relationship_type"`
	Reason string `json:"reason"`
	Status string `json:"status"`
	CreatedBy string `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedBy string `json:"updated_by,omitempty"`
	ChangeReason string `json:"change_reason,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

type RelationshipInput struct {
	ProjectID string
	SourceMemoryID string
	TargetMemoryID string
	RelationshipType string
	UserID string
	Reason string
}

type relationshipRepository interface {
	ListRelationships(ctx context.Context, projectID, memoryID string) ([]Relationship, error)
	CreateRelationship(ctx context.Context, input RelationshipInput) (Relationship, error)
	SetRelationshipStatus(ctx context.Context, userID, projectID, relationshipID, status, reason string) error
}

type SearchInput struct {
	UserID       string
	ProjectID    string
	RuntimeRunID string
	TaskID       string
	RuntimeTurnID string
	Query        string
	Limit        int
}

type CandidateInput struct {
	ScopeType       string
	ScopeID         string
	UserID          string
	ProjectID       string
	RuntimeRunID    string
	TaskID          string
	RuntimeTurnID   string
	MemoryType      string
	Title           string
	Content         string
	SourceType      string
	SourceReference string
	Confidence      float64
	TrustLevel      string
	Metadata        map[string]any
	Reason          string
}

type Repository interface {
	Retrieve(ctx context.Context, input SearchInput) ([]Record, error)
	CreateCandidate(ctx context.Context, input CandidateInput) (Record, error)
	ReviewCandidate(ctx context.Context, reviewerUserID, projectID, candidateID, decision, reason string) error
}

type ProjectAuthorizer interface {
	CheckProjectPermission(ctx context.Context, userID, projectID string, permissionKeys ...string) error
}

type Candidate struct {
	ID           string    `json:"id"`
	Reason       string    `json:"reason"`
	ReviewStatus string    `json:"review_status"`
	CreatedAt    time.Time `json:"created_at"`
	Memory       Record    `json:"memory"`
}

type MemoryVersion struct {
	ID              string    `json:"id"`
	Version         int       `json:"version"`
	Content         string    `json:"content"`
	SourceType      string    `json:"source_type"`
	SourceReference string    `json:"source_reference"`
	Confidence      float64   `json:"confidence"`
	TrustLevel      string    `json:"trust_level"`
	ChangeReason    string    `json:"change_reason"`
	ChangedByType   string    `json:"changed_by_type"`
	CreatedAt       time.Time `json:"created_at"`
	ValidUntil      *time.Time `json:"valid_until,omitempty"`
}

type managementRepository interface {
	ListProjectRecords(ctx context.Context, projectID, status string) ([]Record, error)
	ListPendingCandidates(ctx context.Context, projectID string) ([]Candidate, error)
	RecordProjectAccess(ctx context.Context, userID, projectID string, memoryIDs []string) error
}

type lifecycleRepository interface {
	managementRepository
	ListMemoryVersions(ctx context.Context, projectID, memoryID string) ([]MemoryVersion, error)
	UpdateMemoryStatus(ctx context.Context, userID, projectID, memoryID, status, reason string) error
	SetMemoryExpiration(ctx context.Context, userID, projectID, memoryID string, validUntil *time.Time, reason string) error
}

type Service struct {
	repository Repository
	projects   ProjectAuthorizer
}

func NewService(repository Repository, projects ProjectAuthorizer) (*Service, error) {
	if repository == nil || projects == nil {
		return nil, ErrDependenciesRequired
	}
	return &Service{repository: repository, projects: projects}, nil
}

func (s *Service) Retrieve(ctx context.Context, input SearchInput) ([]Record, error) {
	input.Query = normalize(input.Query, 2000)
	if input.UserID == "" || input.ProjectID == "" || input.RuntimeRunID == "" || input.Query == "" {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, input.UserID, input.ProjectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return nil, ErrForbidden
	}
	if input.Limit < 0 { return nil, ErrInvalidInput }
	return s.repository.Retrieve(ctx, input)
}

func (s *Service) CreateCandidate(ctx context.Context, input CandidateInput) (Record, error) {
	input.Title = normalize(input.Title, 240)
	input.Content = normalize(input.Content, 6000)
	input.Reason = normalize(input.Reason, 2000)
	input.MemoryType = normalize(input.MemoryType, 80)
	if input.UserID == "" || input.ProjectID == "" || input.Title == "" || input.Content == "" ||
		input.Reason == "" || input.MemoryType == "" || !validScope(input) ||
		!validSource(input.SourceType) || !validTrust(input.TrustLevel) ||
		input.Confidence < 0 || input.Confidence > 1 {
		return Record{}, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, input.UserID, input.ProjectID, "assessment.execute", "assessment.manage",
	); err != nil {
		return Record{}, ErrForbidden
	}
	return s.repository.CreateCandidate(ctx, input)
}

// ListProjectRecords exposes only records whose project_id matches the explicitly
// selected Project. Global Memory is deliberately excluded from a Project view.
func (s *Service) ListProjectRecords(ctx context.Context, userID, projectID, status string) ([]Record, error) {
	if userID == "" || projectID == "" {
		return nil, ErrInvalidInput
	}
	if status != "" && !validMemoryStatus(status) {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		return nil, ErrForbidden
	}
	repository, ok := s.repository.(managementRepository)
	if !ok {
		return nil, ErrDependenciesRequired
	}
	items, err := repository.ListProjectRecords(ctx, projectID, status)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	if len(ids) > 0 {
		if err := repository.RecordProjectAccess(ctx, userID, projectID, ids); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *Service) ListPendingCandidates(ctx context.Context, userID, projectID string) ([]Candidate, error) {
	if userID == "" || projectID == "" {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		return nil, ErrForbidden
	}
	repository, ok := s.repository.(managementRepository)
	if !ok {
		return nil, ErrDependenciesRequired
	}
	items, err := repository.ListPendingCandidates(ctx, projectID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.Memory.ID)
	}
	if len(ids) > 0 {
		if err := repository.RecordProjectAccess(ctx, userID, projectID, ids); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func validMemoryStatus(value string) bool {
	switch value {
	case "CANDIDATE", "ACTIVE", "SUPERSEDED", "EXPIRED", "INVALIDATED", "ARCHIVED":
		return true
	default:
		return false
	}
}

func (s *Service) ListVersions(ctx context.Context, userID, projectID, memoryID string) ([]MemoryVersion, error) {
	if userID == "" || projectID == "" || memoryID == "" {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		return nil, ErrForbidden
	}
	repository, ok := s.repository.(lifecycleRepository)
	if !ok {
		return nil, ErrDependenciesRequired
	}
	versions, err := repository.ListMemoryVersions(ctx, projectID, memoryID)
	if err != nil {
		return nil, err
	}
	if len(versions) > 0 {
		if err := repository.RecordProjectAccess(ctx, userID, projectID, []string{memoryID}); err != nil {
			return nil, err
		}
	}
	return versions, nil
}

func (s *Service) UpdateStatus(ctx context.Context, userID, projectID, memoryID, status, reason string) error {
	status = strings.ToUpper(strings.TrimSpace(status))
	reason = normalize(reason, 2000)
	if userID == "" || projectID == "" || memoryID == "" || reason == "" ||
		(status != "ARCHIVED" && status != "INVALIDATED") {
		return ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID, "assessment.manage", "project.manage"); err != nil {
		return ErrForbidden
	}
	repository, ok := s.repository.(lifecycleRepository)
	if !ok {
		return ErrDependenciesRequired
	}
	return repository.UpdateMemoryStatus(ctx, userID, projectID, memoryID, status, reason)
}

// SetExpiration updates the validity boundary while preserving an immutable version.
func (s *Service) SetExpiration(ctx context.Context, userID, projectID, memoryID string, validUntil *time.Time, reason string) error {
	reason = normalize(reason, 2000)
	if userID == "" || projectID == "" || memoryID == "" || reason == "" || (validUntil != nil && !validUntil.After(time.Now())) { return ErrInvalidInput }
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID, "assessment.manage", "project.manage"); err != nil { return ErrForbidden }
	repository, ok := s.repository.(lifecycleRepository)
	if !ok { return ErrDependenciesRequired }
	return repository.SetMemoryExpiration(ctx, userID, projectID, memoryID, validUntil, reason)
}

func (s *Service) ListRelationships(ctx context.Context, userID, projectID, memoryID string) ([]Relationship, error) {
	if userID == "" || projectID == "" || memoryID == "" {
		return nil, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage"); err != nil {
		return nil, ErrForbidden
	}
	repository, ok := s.repository.(relationshipRepository)
	if !ok {
		return nil, ErrDependenciesRequired
	}
	items, err := repository.ListRelationships(ctx, projectID, memoryID)
	if err != nil {
		return nil, err
	}
	accessLogger, ok := s.repository.(managementRepository)
	if !ok {
		return nil, ErrDependenciesRequired
	}
	accessedMemoryIDs := []string{memoryID}
	for _, item := range items {
		accessedMemoryIDs = append(accessedMemoryIDs, item.SourceMemoryID, item.TargetMemoryID)
	}
	if err := accessLogger.RecordProjectAccess(ctx, userID, projectID, uniqueMemoryIDs(accessedMemoryIDs)); err != nil {
		return nil, err
	}
	return items, nil
}

func uniqueMemoryIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}

func (s *Service) CreateRelationship(ctx context.Context, input RelationshipInput) (Relationship, error) {
	input.RelationshipType = strings.ToUpper(strings.TrimSpace(input.RelationshipType))
	input.Reason = normalize(input.Reason, 2000)
	if input.UserID == "" || input.ProjectID == "" || input.SourceMemoryID == "" ||
		input.TargetMemoryID == "" || input.SourceMemoryID == input.TargetMemoryID ||
		input.Reason == "" || !validRelationshipType(input.RelationshipType) {
		return Relationship{}, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, input.UserID, input.ProjectID,
		"assessment.manage", "project.manage"); err != nil {
		return Relationship{}, ErrForbidden
	}
	repository, ok := s.repository.(relationshipRepository)
	if !ok {
		return Relationship{}, ErrDependenciesRequired
	}
	return repository.CreateRelationship(ctx, input)
}

func (s *Service) SetRelationshipStatus(
	ctx context.Context, userID, projectID, relationshipID, status, reason string,
) error {
	status = strings.ToUpper(strings.TrimSpace(status))
	reason = normalize(reason, 2000)
	if userID == "" || projectID == "" || relationshipID == "" ||
		(status != "ACTIVE" && status != "REMOVED") || reason == "" {
		return ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(ctx, userID, projectID,
		"assessment.manage", "project.manage"); err != nil {
		return ErrForbidden
	}
	repository, ok := s.repository.(relationshipRepository)
	if !ok {
		return ErrDependenciesRequired
	}
	return repository.SetRelationshipStatus(ctx, userID, projectID, relationshipID, status, reason)
}

func validRelationshipType(value string) bool {
	switch value {
	case "RELATED_TO", "SUPERSEDES", "CONTRADICTS", "DERIVED_FROM", "DUPLICATES":
		return true
	default:
		return false
	}
}

func (s *Service) ReviewCandidate(
	ctx context.Context,
	reviewerUserID, projectID, candidateID, decision, reason string,
) error {
	if reviewerUserID == "" || projectID == "" || candidateID == "" ||
		(decision != "APPROVED" && decision != "REJECTED") {
		return ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, reviewerUserID, projectID, "assessment.manage", "project.manage",
	); err != nil {
		return ErrForbidden
	}
	return s.repository.ReviewCandidate(ctx, reviewerUserID, projectID, candidateID, decision, normalize(reason, 2000))
}

func validScope(input CandidateInput) bool {
	switch input.ScopeType {
	case "TURN":
		return input.ScopeID != "" && input.RuntimeTurnID != "" && input.RuntimeRunID != "" && input.TaskID != ""
	case "TASK":
		return input.ScopeID != "" && input.TaskID != "" && input.RuntimeRunID != ""
	case "RUN":
		return input.ScopeID != "" && input.RuntimeRunID != ""
	case "PROJECT":
		return input.ScopeID == input.ProjectID
	case "GLOBAL":
		return input.ScopeID == ""
	default:
		return false
	}
}

func validSource(value string) bool {
	switch value {
	case "USER_INPUT", "DATABASE_RECORD", "TOOL_RESULT", "VERIFIED_EVIDENCE",
		"LLM_SUMMARY", "KNOWLEDGE_REFERENCE", "SYSTEM_EVENT", "MANUAL_CONFIRMATION":
		return true
	default:
		return false
	}
}

func validTrust(value string) bool {
	switch value {
	case "T1", "T2", "T3", "T4", "T5":
		return true
	default:
		return false
	}
}

func normalize(value string, maximum int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) > maximum {
		return string(runes[:maximum])
	}
	return value
}

var (
	ErrDependenciesRequired = project.ErrInvalidInput
	ErrInvalidInput          = project.ErrInvalidInput
	ErrForbidden             = project.ErrForbidden
	ErrNotFound              = project.ErrNotFound
)
