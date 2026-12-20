package contextwindow

import (
	"context"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"strings"
	"testing"
)

type model struct{ calls int }

func (m *model) Complete(_ context.Context, r domain.CompletionRequest) (domain.CompletionResponse, error) {
	m.calls++
	return domain.CompletionResponse{Message: domain.Message{Content: "short summary"}}, nil
}
func (m *model) Stream(context.Context, domain.CompletionRequest, func(domain.StreamChunk)) (domain.CompletionResponse, error) {
	panic("unexpected")
}
func TestCompactPreservesInstructionsAndLastTurn(t *testing.T) {
	client := &model{}
	manager := Manager{Client: client, Window: 2500, Reserve: 300}
	req := domain.CompletionRequest{Messages: []domain.Message{{Role: domain.RoleSystem, Content: "rules"}, {Role: domain.RoleUser, Content: strings.Repeat("a", 1500)}, {Role: domain.RoleAssistant, Content: "old response"}, {Role: domain.RoleUser, Content: "latest"}, {Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "x", Name: "tool", Arguments: `{}`}}}, {Role: domain.RoleTool, ToolCallID: "x", Content: "tool result"}}}
	got, err := manager.Prepare(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls == 0 || got.Messages[0].Content != "rules" || got.Messages[2].Content != "latest" || got.Messages[len(got.Messages)-1].ToolCallID != "x" || got.MaxTokens != 300 {
		t.Fatalf("compact: %+v calls %d", got, client.calls)
	}
	if len(req.Messages) != 6 {
		t.Fatal("mutated history")
	}
}

func TestCompactSplitsOversizedHistoryMessage(t *testing.T) {
	client := &model{}
	manager := Manager{Client: client, Window: 2500, Reserve: 300}
	req := domain.CompletionRequest{Messages: []domain.Message{{Role: domain.RoleSystem, Content: "rules"}, {Role: domain.RoleUser, Content: "old"}, {Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "id", Name: "tool", Arguments: `{}`}}}, {Role: domain.RoleAssistant, Content: strings.Repeat("данные\\\"", 1200)}, {Role: domain.RoleUser, Content: "latest"}}}
	got, err := manager.Prepare(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls < 2 || got.Messages[len(got.Messages)-1].Content != "latest" {
		t.Fatalf("unexpected result %+v calls %d", got, client.calls)
	}
}

func TestSummariesAreReused(t *testing.T) {
	client := &model{}
	manager := Manager{Client: client, Window: 2500, Reserve: 300}
	req := domain.CompletionRequest{Messages: []domain.Message{{Role: domain.RoleUser, Content: strings.Repeat("x", 3000)}, {Role: domain.RoleUser, Content: "latest"}}}
	if _, err := manager.Prepare(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	calls := client.calls
	if _, err := manager.Prepare(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if client.calls != calls {
		t.Fatalf("repeated calls: before %d after %d", calls, client.calls)
	}
}

func TestOldToolOutputShortenedWithoutModelCall(t *testing.T) {
	client := &model{}
	manager := Manager{Client: client, Window: 4000, Reserve: 500}
	large := strings.Repeat("а", 5000)
	req := domain.CompletionRequest{Messages: []domain.Message{{Role: domain.RoleUser, Content: "old"}, {Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "id", Name: "tool", Arguments: `{}`}}}, {Role: domain.RoleTool, ToolCallID: "id", Content: large}, {Role: domain.RoleUser, Content: "hello"}}}
	got, err := manager.Prepare(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls != 0 || !strings.Contains(got.Messages[2].Content, "shortened for context") || req.Messages[2].Content != large || got.Messages[2].ToolCallID != "id" {
		t.Fatalf("unexpected result or modified source: calls %d", client.calls)
	}
}

func TestCompactCurrentToolResult(t *testing.T) {
	client := &model{}
	manager := Manager{Client: client, Window: 4000, Reserve: 500}
	large := strings.Repeat("content ", 1000)
	req := domain.CompletionRequest{Messages: []domain.Message{{Role: domain.RoleUser, Content: "read file"}, {Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "id", Name: "tool", Arguments: `{}`}}}, {Role: domain.RoleTool, ToolCallID: "id", Content: large}}}
	got, err := manager.Prepare(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if client.calls == 0 || !strings.Contains(got.Messages[2].Content, "summarized") || got.Messages[2].ToolCallID != "id" || req.Messages[2].Content != large {
		t.Fatalf("unexpected result or modified source: calls %d", client.calls)
	}
}
