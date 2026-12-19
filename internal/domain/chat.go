package domain

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role             Role
	Content          string
	ReasoningContent string
	ToolCalls        []ToolCall
	ToolCallID       string
}

type ToolDefinition struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	CachedTokens     int
	ReasoningTokens  int
}

type FinishReason string

const (
	FinishStop      FinishReason = "stop"
	FinishToolCalls FinishReason = "tool_calls"
	FinishLength    FinishReason = "length"
)

type CompletionRequest struct {
	Messages        []Message
	Tools           []ToolDefinition
	ReasoningEffort ReasoningEffort
}

type CompletionResponse struct {
	ID           string
	Model        string
	Message      Message
	FinishReason FinishReason
	Usage        *Usage
	CostUSD      *float64
}

type Chat interface {
	Send(ctx context.Context, prompt string) (Message, error)
}

type StreamingChat interface {
	Chat
	Stream(ctx context.Context, prompt string, emit func(string)) (Message, error)
}

type ReasoningEffort string

const (
	EffortNone   ReasoningEffort = "none"
	EffortLow    ReasoningEffort = "low"
	EffortMedium ReasoningEffort = "medium"
	EffortHigh   ReasoningEffort = "high"
)

func ParseReasoningEffort(value string) (ReasoningEffort, error) {
	effort := ReasoningEffort(strings.ToLower(strings.TrimSpace(value)))
	switch effort {
	case EffortNone, EffortLow, EffortMedium, EffortHigh:
		return effort, nil
	default:
		return "", fmt.Errorf("допустимые уровни: none, low, medium, high")
	}
}

type CompletionClient interface {
	Complete(ctx context.Context, request CompletionRequest) (CompletionResponse, error)
	Stream(ctx context.Context, request CompletionRequest, emit func(string)) (CompletionResponse, error)
}
