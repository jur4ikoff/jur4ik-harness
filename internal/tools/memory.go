package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"strings"
)

type MemoryStore interface {
	SaveMemory(context.Context, string, string, string, []float64) error
}
type SaveMemory struct {
	Store          MemoryStore
	Embedder       domain.Embedder
	Session, Model string
}

func (SaveMemory) Definition() domain.ToolDefinition {
	return domain.ToolDefinition{Name: "save_memory", Description: "Save a durable fact or preference that will be useful in future conversations.", Parameters: json.RawMessage(`{"type":"object","properties":{"content":{"type":"string"}},"required":["content"],"additionalProperties":false}`)}
}
func (t SaveMemory) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	var args struct {
		Content string `json:"content"`
	}
	if json.Unmarshal(raw, &args) != nil || strings.TrimSpace(args.Content) == "" {
		return "", fmt.Errorf("content is required")
	}
	vector, err := t.Embedder.Embed(ctx, t.Model, args.Content)
	if err != nil {
		return "", err
	}
	session := domain.SessionFromContext(ctx)
	if session == "" {
		session = t.Session
	}
	if err = t.Store.SaveMemory(ctx, session, args.Content, t.Model, vector); err != nil {
		return "", err
	}
	return "Memory saved", nil
}
