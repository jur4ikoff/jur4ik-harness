package tools_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

type testTool struct {
	definition domain.ToolDefinition
	callCount  int
}

func (t *testTool) Definition() domain.ToolDefinition {
	return t.definition
}

func (t *testTool) Execute(_ context.Context, args json.RawMessage) (string, error) {
	t.callCount++
	return string(args), nil
}

func TestRegistryDefinitionsAndExecution(t *testing.T) {
	registry := tools.NewRegistry()
	tool := &testTool{definition: domain.ToolDefinition{
		Name: "echo", Description: "Echo arguments",
		Parameters: json.RawMessage(`{"type":"object"}`),
	}}
	if err := registry.Register(tool); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(tool); err == nil {
		t.Fatal("duplicate names must be rejected")
	}
	if err := registry.Register(&testTool{definition: domain.ToolDefinition{Name: "alpha"}}); err != nil {
		t.Fatal(err)
	}
	definitions := registry.Definitions()
	if len(definitions) != 2 || definitions[0].Name != "alpha" || definitions[1].Name != "echo" {
		t.Fatalf("unexpected definitions: %+v", definitions)
	}
	definitions[1].Parameters[0] = '['
	if !json.Valid(registry.Definitions()[1].Parameters) {
		t.Fatal("registry schema was mutated through the returned definitions")
	}
	result, err := registry.Execute(context.Background(), domain.ToolCall{ID: "call-1", Name: "echo", Arguments: `{"text":"hello"}`})
	if err != nil || tool.callCount != 1 {
		t.Fatalf("execution failed: %v", err)
	}
	message := result.Message()
	if message.Role != domain.RoleTool || message.ToolCallID != "call-1" || !strings.Contains(message.Content, "hello") {
		t.Fatalf("invalid tool result message: %+v", message)
	}
}

func TestRegistryRejectsInvalidCalls(t *testing.T) {
	registry := tools.NewRegistry()
	tool := &testTool{definition: domain.ToolDefinition{Name: "echo"}}
	if err := registry.Register(tool); err != nil {
		t.Fatal(err)
	}
	for _, call := range []domain.ToolCall{
		{ID: "call-1", Name: "unknown", Arguments: `{}`},
		{ID: "call-2", Name: "echo", Arguments: `not JSON`},
		{ID: "call-3", Name: "echo", Arguments: `[]`},
		{Name: "echo", Arguments: `{}`},
	} {
		if _, err := registry.Execute(context.Background(), call); err == nil {
			t.Fatalf("invalid tool call accepted: %+v", call)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := registry.Execute(ctx, domain.ToolCall{ID: "call-4", Name: "echo", Arguments: `{}`}); err == nil || tool.callCount != 0 {
		t.Fatal("cancelled or invalid calls must not execute a tool")
	}
}
