package toolgateway

import (
	"context"
	"encoding/json"
	"time"

	"github.com/shihao101/guiche/internal/evidence"
)

type TargetScope struct {
	TargetType      string
	TargetValue     string
	NormalizedValue string
}

type Request struct {
	RequestID            string
	ToolRunID            string
	PolicyDecisionID     string
	RuntimeRunID         string
	ProjectID            string
	EngagementID         string
	TaskID               string
	AgentRunID           string
	OwnerUserID          string
	AuthorizationID      string
	TaskTitle            string
	TaskDescription      string
	Domain               string
	CapabilityKey        string
	RequiredCapabilities []string
	TargetRefs           []string
	TaskTargetRefs       []string
	IncludedScopes       []TargetScope
	ExcludedScopes       []TargetScope
	Evidence             []evidence.Record
	Parameters           map[string]any
	MaxDuration          time.Duration
	MaxOutputBytes       int64
}

type Result struct {
	ToolRunID     string          `json:"tool_run_id"`
	CapabilityKey string          `json:"capability_key"`
	EvidenceID    string          `json:"evidence_id"`
	Output        json.RawMessage `json:"output"`
	Duration      time.Duration   `json:"duration"`
}

type Handler interface {
	Execute(ctx context.Context, request Request) ([]byte, error)
}

type HandlerFunc func(context.Context, Request) ([]byte, error)

func (f HandlerFunc) Execute(ctx context.Context, request Request) ([]byte, error) {
	return f(ctx, request)
}
