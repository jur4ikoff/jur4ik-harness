package domain

import (
	"context"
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
	Model            string
	Content          string
	ReasoningContent string
	ToolCalls        []ToolCall
	ToolCallID       string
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
	Model           string
	MaxTokens       int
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

type StreamChunk struct {
	Status   string
	Model    string
	Text     string
	ToolCall *ToolCall
}

type Chat interface {
	Send(ctx context.Context, prompt string) (Message, error)
}

type StreamingChat interface {
	Chat
	Stream(ctx context.Context, prompt string, emit func(StreamChunk)) (Message, error)
}

type Command struct {
	Name        string
	Description string
	Options     []CommandOption
}

type CommandOption struct {
	Value       string
	Description string
}

type CommandSource interface {
	Commands() []Command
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

type LLMProvider interface {
	Complete(ctx context.Context, request CompletionRequest) (CompletionResponse, error)
	Stream(ctx context.Context, request CompletionRequest, emit func(StreamChunk)) (CompletionResponse, error)
}

type Embedder interface {
	Embed(context.Context, string, string) ([]float64, error)
}

// SessionInfo describes a persisted conversation.
type SessionInfo struct {
	ID           string
	CreatedAt    string
	MessageCount int
}

type SessionHistory interface {
	History() (string, []Message)
	Sessions(context.Context) ([]SessionInfo, error)
	SwitchSession(context.Context, string) ([]Message, error)
	NewSession(context.Context) (string, error)
}

type sessionContextKey struct{}

func WithSession(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionContextKey{}, id)
}
func SessionFromContext(ctx context.Context) string {
	id, _ := ctx.Value(sessionContextKey{}).(string)
	return id
}
