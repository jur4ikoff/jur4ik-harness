package domain

import (
	"context"
	"encoding/json"
)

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

type ToolResult struct {
	ToolCallID string
	Content    string
}

func (r ToolResult) Message() Message {
	return Message{Role: RoleTool, ToolCallID: r.ToolCallID, Content: r.Content}
}

type Tool interface {
	Definition() ToolDefinition
	Execute(ctx context.Context, arguments json.RawMessage) (string, error)
}

type ToolRegistry interface {
	Register(tool Tool) error
	Definitions() []ToolDefinition
	Execute(ctx context.Context, call ToolCall) (ToolResult, error)
}
