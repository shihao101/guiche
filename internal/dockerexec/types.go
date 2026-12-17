package dockerexec

import (
	"context"
	"errors"
	"time"
)

var (
	ErrDisabled = errors.New("Kali Docker execution is not configured")
	ErrInvalidConfig = errors.New("Kali Docker configuration is invalid")
	ErrInvalidExecution = errors.New("Kali tool execution request is invalid")
	ErrOutputLimit = errors.New("Kali tool output exceeded the configured limit")
)

type Config struct {
	SocketPath string
	ImageReference string
	NetworkName string
	WorkRoot string
	HTTPProxy string
	HTTPSProxy string
	AllProxy string
	NoProxy string
	MemoryBytes int64
	NanoCPUs int64
	PidsLimit int64
	OutputLimit int64
	ExecutionTimeout time.Duration
	StopTimeoutSeconds int
}

type ExecutionInput struct {
	RequestID        string
	ToolRunID        string
	PolicyDecisionID string
	TargetRef        string
	ProjectID        string
	EngagementID     string
	TaskID            string
	AgentRunID        string
	ToolKey           string
	CapabilityKey     string
	Ports              string
	ServiceDetection   bool
	TimingTemplate     *int
	MaxRetries         *int64
	HostTimeoutSeconds int64
	MaxDurationSeconds int64
	MaxOutputBytes int64
	Target            string
	ResolvedIP        string
}

type ExecutionResult struct {
	ToolKey     string
	Transport  string
	Ports              string
	ServiceDetection   bool
	TimingTemplate     *int
	MaxRetries         *int64
	HostTimeoutSeconds int64
	Target      string
	ResolvedIP  string
	ContainerID string
	ExitCode int
	Stdout string
	Stderr string
	Duration time.Duration
	StartedAt time.Time
	CompletedAt time.Time
}

type Engine interface {
	EnsureNetwork(context.Context, string) error
	EnsureImage(context.Context, string) error
	CreateContainer(context.Context, ContainerCreate) (string, error)
	StartContainer(context.Context, string) error
	WaitContainer(context.Context, string) (int, error)
	ContainerLogs(context.Context, string, int64) ([]byte, []byte, error)
	StopContainer(context.Context, string, int) error
	RemoveContainer(context.Context, string) error
}

type ContainerCreate struct {
	Name string
	Image string
	Command []string
	Capabilities []string
	Environment []string
	Labels map[string]string
	Network string
	WorkingDirectory string
	User string
	MemoryBytes int64
	NanoCPUs int64
	PidsLimit int64
	InputPath string
	OutputPath string
}

type APIError struct {
	StatusCode int
	Message string
}
func (e *APIError) Error() string { return e.Message }
