package asset

import (
	"context"
	"time"
)

type Asset struct {
	ID                   string         `json:"id"`
	ProjectID            string         `json:"project_id"`
	EngagementID         *string        `json:"engagement_id,omitempty"`
	AssetType            string         `json:"asset_type"`
	Domain               string         `json:"domain"`
	Name                 string         `json:"name"`
	Identifier           string         `json:"identifier"`
	NormalizedIdentifier string         `json:"normalized_identifier"`
	SourceType           string         `json:"source_type"`
	AuthorizationStatus  string         `json:"authorization_status"`
	Criticality          string         `json:"criticality"`
	RiskPriority         int            `json:"risk_priority"`
	Status               string         `json:"status"`
	Metadata             map[string]any `json:"metadata"`
	DiscoveredAt         *time.Time     `json:"discovered_at,omitempty"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
}

type CreateInput struct {
	ProjectID    string
	EngagementID string
	AssetType    string
	Domain       string
	Name         string
	Identifier   string
	Criticality  string
	RiskPriority int
	Metadata     map[string]any
}

type Filter struct {
	EngagementID        string
	AssetType           string
	Domain              string
	AuthorizationStatus string
	Limit               int
}

type Relation struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	SourceID    string    `json:"source_asset_id"`
	TargetID    string    `json:"target_asset_id"`
	Relation    string    `json:"relation_type"`
	Confidence  string    `json:"confidence"`
	SourceRef   string    `json:"source_ref"`
	CreatedAt   time.Time `json:"created_at"`
}

type CreateRelationInput struct {
	ProjectID  string
	SourceID   string
	TargetID   string
	Relation   string
	Confidence string
	SourceRef  string
}

type Repository interface {
	Create(context.Context, Asset) (Asset, error)
	List(context.Context, string, Filter) ([]Asset, error)
	CreateRelation(context.Context, Relation) (Relation, error)
	ListRelations(context.Context, string, string) ([]Relation, error)
}
