package controller_test

import (
	"context"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

type captureModel struct{ requests []domain.CompletionRequest }

func (m *captureModel) Complete(_ context.Context, req domain.CompletionRequest) (domain.CompletionResponse, error) {
	m.requests = append(m.requests, req)
	return domain.CompletionResponse{Message: domain.Message{Role: domain.RoleAssistant, Content: "done"}}, nil
}
func (m *captureModel) Stream(ctx context.Context, req domain.CompletionRequest, _ func(domain.StreamChunk)) (domain.CompletionResponse, error) {
	return m.Complete(ctx, req)
}

func TestChatIncludesCurrentInstructionsAndSkillCatalog(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "work")
	skillRoot := filepath.Join(root, "skills")
	skillDir := filepath.Join(skillRoot, "example")
	for _, path := range []string{dir, skillDir} {
		if err := os.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "AGENTS.md"), "root instruction")
	write(filepath.Join(dir, "AGENTS.md"), "local instruction")
	write(filepath.Join(skillDir, "SKILL.md"), "---\nname: example\ndescription: useful skill\n---\nfull skill body\n")
	model := &captureModel{}
	chat := controller.NewChat(model, domain.EffortNone, tools.NewRegistry(), 2)
	chat.SetWorkspace(root, dir)
	chat.SetSkillsRoot(skillRoot)
	if _, err := chat.Send(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, "AGENTS.md"), "updated instruction")
	if _, err := chat.Send(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	for i, req := range model.requests {
		if req.Messages[0].Role != domain.RoleSystem {
			t.Fatalf("missing system message: %+v", req.Messages)
		}
		content := req.Messages[0].Content
		if !strings.Contains(content, "root instruction") || !strings.Contains(content, "example: useful skill") || strings.Contains(content, "full skill body") {
			t.Fatalf("unexpected context: %s", content)
		}
		expected := "local instruction"
		if i == 1 {
			expected = "updated instruction"
		}
		if !strings.Contains(content, expected) {
			t.Fatalf("missing %q: %s", expected, content)
		}
		count := 0
		for _, msg := range req.Messages {
			if msg.Role == domain.RoleSystem {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("system messages: %d", count)
		}
	}
}

type memoryHistory struct{ messages []domain.Message }

func (s *memoryHistory) Sessions(context.Context) ([]domain.SessionInfo, error) {
	return []domain.SessionInfo{{ID: "session"}}, nil
}
func (s *memoryHistory) Load(_ context.Context, _ string) ([]domain.Message, error) {
	return append([]domain.Message(nil), s.messages...), nil
}
func (s *memoryHistory) Append(_ context.Context, _ string, messages []domain.Message) error {
	s.messages = append(s.messages, messages...)
	return nil
}
func TestChatRestoresHistory(t *testing.T) {
	store := &memoryHistory{}
	firstModel := &captureModel{}
	first := controller.NewChat(firstModel, domain.EffortNone, tools.NewRegistry(), 2)
	if err := first.SetPersistence(context.Background(), store, "session"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Send(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	secondModel := &captureModel{}
	second := controller.NewChat(secondModel, domain.EffortNone, tools.NewRegistry(), 2)
	if err := second.SetPersistence(context.Background(), store, "session"); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Send(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	messages := secondModel.requests[0].Messages
	if len(messages) != 3 || messages[0].Content != "first" || messages[1].Content != "done" || messages[2].Content != "second" || len(store.messages) != 4 {
		t.Fatalf("restored: %+v stored %+v", messages, store.messages)
	}
}

func TestChatWaitsForToolsAndSupportsCancellation(t *testing.T) {
	model := &captureModel{}
	chat := controller.NewChat(model, domain.EffortNone, tools.NewRegistry(), 2)
	ready := make(chan struct{})
	chat.SetReadyWaiter(func(ctx context.Context) error {
		select {
		case <-ready:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := chat.Send(ctx, "cancelled"); err != context.Canceled {
		t.Fatalf("cancellation: %v", err)
	}
	close(ready)
	if _, err := chat.Send(context.Background(), "ready"); err != nil || len(model.requests) != 1 {
		t.Fatalf("request after readiness: %v", err)
	}
}

func TestModelCommandSelectsRoute(t *testing.T) {
	model := &captureModel{}
	chat := controller.NewChat(model, domain.EffortNone, tools.NewRegistry(), 2)
	chat.SetModels("qwen-local", []string{"qwen-local", "chatgpt-subscription"})
	result, err := chat.Send(context.Background(), "/model chatgpt-subscription")
	if err != nil || !strings.Contains(result.Content, "chatgpt-subscription") || len(model.requests) != 0 {
		t.Fatalf("select: %+v %v", result, err)
	}
	if _, err = chat.Send(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	if model.requests[0].Model != "chatgpt-subscription" {
		t.Fatalf("wrong model: %+v", model.requests[0])
	}
	if _, err = chat.Send(context.Background(), "/model unknown"); err != nil {
		t.Fatal(err)
	}
	if _, err = chat.Send(context.Background(), "again"); err != nil {
		t.Fatal(err)
	}
	if model.requests[1].Model != "chatgpt-subscription" {
		t.Fatal("invalid model changed selection")
	}
}

func TestSessionSwitchChangesModelHistory(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	model := &captureModel{}
	chat := controller.NewChat(model, domain.EffortNone, tools.NewRegistry(), 2)
	if err = chat.SetPersistence(ctx, store, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err = chat.Send(ctx, "first question"); err != nil {
		t.Fatal(err)
	}
	id, err := chat.NewSession(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = chat.Send(ctx, "second question"); err != nil {
		t.Fatal(err)
	}
	if len(model.requests[1].Messages) != 1 || model.requests[1].Messages[0].Content != "second question" {
		t.Fatalf("history leaked: %+v", model.requests[1].Messages)
	}
	if _, err = chat.SwitchSession(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err = chat.Send(ctx, "continue"); err != nil {
		t.Fatal(err)
	}
	msgs := model.requests[2].Messages
	if len(msgs) != 3 || msgs[0].Content != "first question" || msgs[2].Content != "continue" {
		t.Fatalf("wrong history %+v", msgs)
	}
	if _, err = chat.SwitchSession(ctx, id); err != nil {
		t.Fatal(err)
	}
	_, history := chat.History()
	if len(history) != 2 || history[0].Content != "second question" {
		t.Fatalf("wrong restored history %+v", history)
	}
}
