package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/modelgateway"
)

type GatewayModelClient struct {
	gateway *modelgateway.Service
}

func NewGatewayModelClient(gateway *modelgateway.Service) (*GatewayModelClient, error) {
	if gateway == nil {
		return nil, errors.New("Model Gateway is required by Runtime")
	}
	return &GatewayModelClient{gateway: gateway}, nil
}

func (c *GatewayModelClient) SelectModel(ctx context.Context, requiredCapabilities []string) (ModelReference, error) {
	model, err := c.gateway.SelectModel(ctx, requiredCapabilities)
	if err != nil {
		return ModelReference{}, err
	}
	return ModelReference{ProviderID: model.ProviderID, ModelID: model.ID}, nil
}

func (c *GatewayModelClient) Generate(ctx context.Context, request ModelRequest) (ModelResponse, error) {
	if request.RequestID == "" {
		id, err := identity.NewUUID()
		if err != nil {
			return ModelResponse{}, err
		}
		request.RequestID = id
	}
	messages := make([]modelgateway.Message, 0, len(request.Messages))
	for _, message := range request.Messages {
		messages = append(messages, modelgateway.Message{Role: message.Role, Content: message.Content})
	}
	response, err := c.gateway.Generate(ctx, modelgateway.GenerateRequest{
		RequestID: request.RequestID, ProjectID: request.ProjectID,
		RunID: request.RunID, TurnID: request.TurnID, TaskID: request.TaskID,
		AgentExecutionID: request.AgentExecutionID, TaskProfile: request.TaskProfile,
		Model:    modelgateway.ModelReference{ProviderID: request.Model.ProviderID, ModelID: request.Model.ModelID},
		Messages: messages, MaxOutputTokens: request.MaxOutputTokens,
		RequiredCapabilities: request.RequiredCapabilities,
		Deadline:             time.Now().Add(2 * time.Minute),
	})
	if err != nil {
		return ModelResponse{}, err
	}
	if response.Content == "" {
		return ModelResponse{}, fmt.Errorf("Model Gateway returned an empty planning response")
	}
	return ModelResponse{
		RequestID: response.RequestID, InvocationID: response.InvocationID, Content: response.Content,
		InputTokens: response.Usage.InputTokens, OutputTokens: response.Usage.OutputTokens,
	}, nil
}
