package agentconsole

import (
	"context"
	"errors"
	"strings"

	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/runtime"
)

type Service struct {
	repository Repository
	projects   ProjectAuthorizer
	runs       ManualRunStarter
}

func NewService(repository Repository, projects ProjectAuthorizer, runs ManualRunStarter) (*Service, error) {
	if repository == nil || projects == nil || runs == nil {
		return nil, errors.New("Agent Console requires Conversation Repository, Project Service and Runtime Repository")
	}
	return &Service{repository: repository, projects: projects, runs: runs}, nil
}

func (s *Service) CreateConversation(
	ctx context.Context,
	userID string,
	input CreateConversationInput,
) (Conversation, error) {
	input.Title = strings.TrimSpace(input.Title)
	if userID == "" || input.ProjectID == "" || input.EngagementID == "" ||
		input.Title == "" || len([]rune(input.Title)) > 160 {
		return Conversation{}, ErrInvalidInput
	}
	if err := s.projects.CheckProjectPermission(
		ctx, userID, input.ProjectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return Conversation{}, ErrForbidden
	}
	projectInfo, err := s.projects.GetProject(ctx, userID, input.ProjectID)
	if err != nil {
		return Conversation{}, ErrNotFound
	}
	if projectInfo.Status != "ACTIVE" {
		return Conversation{}, ErrInvalidInput
	}
	if input.WorkspaceID != "" && input.WorkspaceID != projectInfo.WorkspaceID {
		return Conversation{}, ErrInvalidInput
	}
	engagements, err := s.projects.ListEngagements(ctx, userID, input.ProjectID)
	if err != nil {
		return Conversation{}, err
	}
	found := false
	for _, item := range engagements {
		if item.ID == input.EngagementID && item.ProjectID == input.ProjectID {
			found = true
			break
		}
	}
	if !found {
		return Conversation{}, ErrNotFound
	}
	input.WorkspaceID = projectInfo.WorkspaceID
	return s.repository.CreateConversation(ctx, userID, input)
}

func (s *Service) ListConversations(
	ctx context.Context,
	userID, projectID string,
	limit int,
) ([]Conversation, error) {
	if userID == "" {
		return nil, ErrForbidden
	}
	if projectID != "" {
		if err := s.projects.CheckProjectPermission(
			ctx, userID, projectID,
			"project.read", "assessment.read", "assessment.execute", "assessment.manage",
		); err != nil {
			return nil, ErrForbidden
		}
	}
	return s.repository.ListConversations(ctx, userID, projectID, limit)
}

func (s *Service) GetConversation(ctx context.Context, userID, conversationID string) (Conversation, error) {
	if userID == "" || conversationID == "" {
		return Conversation{}, ErrInvalidInput
	}
	item, err := s.repository.GetConversation(ctx, userID, conversationID)
	if err != nil {
		return Conversation{}, err
	}
	if err := s.projects.CheckProjectPermission(
		ctx, userID, item.ProjectID,
		"project.read", "assessment.read", "assessment.execute", "assessment.manage",
	); err != nil {
		return Conversation{}, ErrForbidden
	}
	return item, nil
}

func (s *Service) UpdateConversationTitle(
	ctx context.Context,
	userID, conversationID, title string,
) (Conversation, error) {
	if _, err := s.GetConversation(ctx, userID, conversationID); err != nil {
		return Conversation{}, err
	}
	return s.repository.UpdateConversationTitle(ctx, userID, conversationID, title)
}

func (s *Service) DeleteConversation(ctx context.Context, userID, conversationID string) error {
	if _, err := s.GetConversation(ctx, userID, conversationID); err != nil {
		return err
	}
	return s.repository.DeleteConversation(ctx, userID, conversationID)
}

func (s *Service) ListMessages(
	ctx context.Context,
	userID, conversationID string,
	limit int,
) ([]Message, error) {
	if _, err := s.GetConversation(ctx, userID, conversationID); err != nil {
		return nil, err
	}
	return s.repository.ListMessages(ctx, userID, conversationID, limit)
}

func (s *Service) SendMessage(
	ctx context.Context,
	userID string,
	input SendMessageInput,
) (CreatedTurn, error) {
	conversation, err := s.GetConversation(ctx, userID, input.ConversationID)
	if err != nil {
		return CreatedTurn{}, err
	}
	if err := s.projects.CheckProjectPermission(
		ctx, userID, conversation.ProjectID,
		"assessment.execute", "assessment.manage",
	); err != nil {
		return CreatedTurn{}, ErrForbidden
	}
	message, turn, err := s.repository.CreateUserMessageTurn(ctx, userID, input)
	if err != nil {
		return CreatedTurn{}, err
	}
	// A previous attempt may have persisted a terminal start failure before a
	// Runtime Run existed. Replaying the same idempotency key returns that
	// durable outcome; a fresh key is required to create a new Control Turn.
	if turn.Status == "FAILED" && turn.RuntimeRunID == "" {
		return CreatedTurn{Message: message, Turn: turn}, nil
	}
	run, err := s.runs.StartManualConsoleRun(ctx, userID, runtime.StartManualConsoleRunInput{
		ControlTurnID: turn.ID,
		Objective: message.Content,
		IdempotencyKey: input.IdempotencyKey,
	})
	if err != nil {
		_ = s.repository.MarkTurnFailed(ctx, userID, turn.ID, err.Error())
		return CreatedTurn{}, err
	}
	turn.RuntimeRunID = run.ID
	turn.RuntimeStatus = string(run.Status)
	// StartManualConsoleRun advances a newly received Turn to PLANNING.
	// For an idempotent retry, preserve the authoritative persisted lifecycle
	// state instead of regressing RUNNING or a terminal Turn back to PLANNING.
	if turn.Status == "RECEIVED" {
		turn.Status = "PLANNING"
	}
	return CreatedTurn{
		Message: message,
		Turn: turn,
		RuntimeRunID: run.ID,
		RuntimeStatus: string(run.Status),
	}, nil
}

func (s *Service) ListTurns(ctx context.Context, userID, conversationID string, limit int) ([]Turn, error) {
	if _, err := s.GetConversation(ctx, userID, conversationID); err != nil {
		return nil, err
	}
	return s.repository.ListTurns(ctx, userID, conversationID, limit)
}

func (s *Service) GetTurn(ctx context.Context, userID, conversationID, turnID string) (Turn, error) {
	if _, err := s.GetConversation(ctx, userID, conversationID); err != nil {
		return Turn{}, err
	}
	return s.repository.GetTurn(ctx, userID, conversationID, turnID)
}

func (s *Service) ListAgentDispatches(
	ctx context.Context,
	userID, conversationID, turnID string,
) ([]AgentDispatch, error) {
	if _, err := s.GetTurn(ctx, userID, conversationID, turnID); err != nil {
		return nil, err
	}
	return s.repository.ListAgentDispatches(ctx, userID, conversationID, turnID)
}

func (s *Service) ListTurnEvents(
	ctx context.Context,
	userID, conversationID string,
	afterSequence int64,
	limit int,
) ([]TurnEvent, error) {
	if _, err := s.GetConversation(ctx, userID, conversationID); err != nil {
		return nil, err
	}
	return s.repository.ListTurnEvents(ctx, userID, conversationID, afterSequence, limit)
}

var _ ProjectAuthorizer = (*project.Service)(nil)
var _ ManualRunStarter = (*runtime.PostgresRepository)(nil)
