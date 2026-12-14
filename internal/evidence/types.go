package evidence

import (
	"context"
	"time"
)

type Record struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	EngagementID   string    `json:"engagement_id,omitempty"`
	TaskID         string    `json:"task_id,omitempty"`
	AssetID        string    `json:"asset_id,omitempty"`
	SourceType     string    `json:"source_type"`
	SourceRef      string    `json:"source_ref"`
	Title          string    `json:"title"`
	Summary        string    `json:"summary"`
	ContentHash    string    `json:"content_hash"`
	ContentType    string    `json:"content_type"`
	SizeBytes      int64     `json:"size_bytes"`
	RedactionState string    `json:"redaction_state"`
	IntegrityState string    `json:"integrity_state"`
	CollectedAt    time.Time `json:"collected_at"`
	CreatedAt      time.Time `json:"created_at"`
	FileKey        string    `json:"-"`
}

type SaveInput struct {
	ProjectID    string
	EngagementID string
	TaskID       string
	AssetID      string
	SourceType   string
	SourceRef    string
	Title        string
	Summary      string
	ContentType  string
	Content      []byte
}

type Repository interface {
	Save(ctx context.Context, input SaveInput) (Record, error)
	ListForTask(ctx context.Context, projectID, taskID string, limit int) ([]Record, error)
	ListForEngagement(ctx context.Context, projectID, engagementID string, limit int) ([]Record, error)
	Read(ctx context.Context, projectID, evidenceID string) (Record, []byte, error)
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) (*Service, error) {
	if repository == nil {
		return nil, ErrRepositoryRequired
	}
	return &Service{repository: repository}, nil
}

func (s *Service) Save(ctx context.Context, input SaveInput) (Record, error) {
	if input.SourceType == "" {
		input.SourceType = "AGENT_OUTPUT"
	}
	return s.repository.Save(ctx, input)
}

func (s *Service) ListForTask(ctx context.Context, projectID, taskID string, limit int) ([]Record, error) {
	return s.repository.ListForTask(ctx, projectID, taskID, limit)
}

func (s *Service) ListForEngagement(ctx context.Context, projectID, engagementID string, limit int) ([]Record, error) {
	return s.repository.ListForEngagement(ctx, projectID, engagementID, limit)
}

func (s *Service) Read(ctx context.Context, projectID, evidenceID string) (Record, []byte, error) {
	return s.repository.Read(ctx, projectID, evidenceID)
}
