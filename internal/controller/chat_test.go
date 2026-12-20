package controller_test

import (
	"context"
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
