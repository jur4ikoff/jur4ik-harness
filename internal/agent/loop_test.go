package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

type modelFunc func(context.Context, domain.CompletionRequest) (domain.CompletionResponse, error)

func (f modelFunc) Complete(ctx context.Context, request domain.CompletionRequest) (domain.CompletionResponse, error) {
	return f(ctx, request)
}

func (f modelFunc) Stream(ctx context.Context, request domain.CompletionRequest, emit func(domain.StreamChunk)) (domain.CompletionResponse, error) {
	response, err := f(ctx, request)
	if err == nil && response.Message.Content != "" {
		emit(domain.StreamChunk{Text: response.Message.Content, Model: response.Model})
	}
	return response, err
}

type mockTool struct {
	name string
	run  func(context.Context, json.RawMessage) (string, error)
}

func (tool mockTool) Definition() domain.ToolDefinition {
	return domain.ToolDefinition{Name: tool.name}
}

func (tool mockTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return tool.run(ctx, args)
}

func toolResponse(calls ...domain.ToolCall) domain.CompletionResponse {
	return domain.CompletionResponse{
		FinishReason: domain.FinishToolCalls,
		Message:      domain.Message{Role: domain.RoleAssistant, ToolCalls: calls},
	}
}

func TestLoopHandlesMultipleCallsAndToolErrors(t *testing.T) {
	registry := tools.NewRegistry()
	for _, tool := range []mockTool{
		{name: "ok", run: func(context.Context, json.RawMessage) (string, error) { return "success", nil }},
		{name: "fail", run: func(context.Context, json.RawMessage) (string, error) { return "partial output", errors.New("failed") }},
	} {
		if err := registry.Register(tool); err != nil {
			t.Fatal(err)
		}
	}
	requests := 0
	client := modelFunc(func(_ context.Context, req domain.CompletionRequest) (domain.CompletionResponse, error) {
		requests++
		if len(req.Tools) != 2 {
			t.Fatalf("tool definitions not sent: %+v", req.Tools)
		}
		if requests == 1 {
			return toolResponse(
				domain.ToolCall{ID: "a", Name: "ok", Arguments: `{}`},
				domain.ToolCall{ID: "b", Name: "fail", Arguments: `{}`},
				domain.ToolCall{ID: "c", Name: "missing", Arguments: `{}`},
			), nil
		}
		if len(req.Messages) != 5 || req.Messages[1].Role != domain.RoleAssistant {
			t.Fatalf("missing assistant call and tool results: %+v", req.Messages)
		}
		for i, id := range []string{"a", "b", "c"} {
			message := req.Messages[i+2]
			if message.Role != domain.RoleTool || message.ToolCallID != id {
				t.Fatalf("tool results are not associated with calls: %+v", req.Messages)
			}
		}
		if req.Messages[2].Content != "success" || !strings.Contains(req.Messages[3].Content, "failed") || !strings.Contains(req.Messages[3].Content, "partial output") || !strings.Contains(req.Messages[4].Content, "not registered") {
			t.Fatalf("invalid tool results: %+v", req.Messages)
		}
		return domain.CompletionResponse{Model: "qwen", FinishReason: domain.FinishStop, Message: domain.Message{Role: domain.RoleAssistant, Content: "done"}}, nil
	})
	var events []string
	result, err := agent.NewLoop(client, registry, 3).Run(context.Background(), domain.CompletionRequest{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "run tools"}},
	}, func(chunk domain.StreamChunk) {
		if chunk.ToolCall != nil {
			events = append(events, chunk.ToolCall.ID)
		}
	})
	if err != nil || requests != 2 || result.Reply.Content != "done" || result.Reply.Model != "qwen" || len(result.History) != 6 || strings.Join(events, ",") != "a,b,c" {
		t.Fatalf("unexpected result: %+v, requests=%d, events=%v, err=%v", result, requests, events, err)
	}
}

func TestLoopStopsAtIterationLimit(t *testing.T) {
	registry := tools.NewRegistry()
	executions := 0
	if err := registry.Register(mockTool{name: "repeat", run: func(context.Context, json.RawMessage) (string, error) {
		executions++
		return "done", nil
	}}); err != nil {
		t.Fatal(err)
	}
	requests := 0
	client := modelFunc(func(context.Context, domain.CompletionRequest) (domain.CompletionResponse, error) {
		requests++
		return toolResponse(domain.ToolCall{ID: "call", Name: "repeat", Arguments: `{}`}), nil
	})
	result, err := agent.NewLoop(client, registry, 2).Run(context.Background(), domain.CompletionRequest{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "repeat"}},
	}, nil)
	if !errors.Is(err, agent.ErrIterationLimit) || requests != 2 || executions != 1 || len(result.History) != 3 {
		t.Fatalf("limit not enforced: requests=%d executions=%d history=%+v err=%v", requests, executions, result.History, err)
	}
}

func TestLoopCancellationSkipsRemainingTools(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	registry := tools.NewRegistry()
	executions := 0
	if err := registry.Register(mockTool{name: "cancel", run: func(ctx context.Context, _ json.RawMessage) (string, error) {
		executions++
		cancel()
		return "partial", ctx.Err()
	}}); err != nil {
		t.Fatal(err)
	}
	requests := 0
	client := modelFunc(func(context.Context, domain.CompletionRequest) (domain.CompletionResponse, error) {
		requests++
		return toolResponse(
			domain.ToolCall{ID: "first", Name: "cancel", Arguments: `{}`},
			domain.ToolCall{ID: "second", Name: "cancel", Arguments: `{}`},
		), nil
	})
	result, err := agent.NewLoop(client, registry, 3).Run(ctx, domain.CompletionRequest{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "cancel"}},
	}, nil)
	if !errors.Is(err, context.Canceled) || requests != 1 || executions != 1 || len(result.History) != 4 {
		t.Fatalf("cancellation not enforced: requests=%d executions=%d history=%+v err=%v", requests, executions, result.History, err)
	}
	if result.History[2].ToolCallID != "first" || result.History[3].ToolCallID != "second" || !strings.Contains(result.History[3].Content, "skipped") {
		t.Fatalf("cancelled batch did not retain matching results: %+v", result.History)
	}
}
