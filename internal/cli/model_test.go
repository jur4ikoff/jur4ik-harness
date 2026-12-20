package cli

import (
	"context"
	"errors"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/storage"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type chatFunc func(context.Context, string) (domain.Message, error)

func (f chatFunc) Send(ctx context.Context, prompt string) (domain.Message, error) {
	return f(ctx, prompt)
}

func TestSentMessagesStayInHistory(t *testing.T) {
	m := model{
		ctx: context.Background(),
		chat: chatFunc(func(_ context.Context, prompt string) (domain.Message, error) {
			return domain.Message{Role: domain.RoleAssistant, Content: "Ответ-заглушка. Вы написали: " + prompt}, nil
		}),
		input:  textinput.New(),
		output: viewport.New(),
	}
	m.output.SoftWrap = true
	m.output.FillHeight = true
	m.resize(80, 24)
	if !strings.Contains(m.View().Content, "(_) _   _ _ __") {
		t.Fatal("the ASCII logo should be visible before the first message")
	}

	for _, prompt := range []string{"first message", "second message"} {
		m.input.SetValue(prompt)
		updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		m = updated.(model)
		if m.header() != "" || strings.Contains(m.View().Content, "(_) _   _ _ __") || m.output.Height() != m.height-4 {
			t.Fatal("the logo must disappear and free space for chat when sending")
		}
		if m.input.Value() != "" || len(m.messages) == 0 {
			t.Fatal("sending must clear the input and retain the message")
		}
		if strings.Contains(m.input.View(), prompt) {
			t.Fatal("submitted message is still visible in the input")
		}
		if !strings.Contains(m.output.GetContent(), prompt) {
			t.Fatalf("sent message %q is missing before the reply", prompt)
		}
		updated, _ = m.Update(cmd())
		m = updated.(model)
	}

	view := m.View().Content
	if got := lipgloss.Height(view); got > m.height {
		t.Fatalf("view height %d exceeds terminal height %d", got, m.height)
	}
	for _, prompt := range []string{"first message", "second message"} {
		if !strings.Contains(view, prompt) || !strings.Contains(view, "Ответ-заглушка. Вы написали: "+prompt) {
			t.Fatalf("dialogue history does not contain %q", prompt)
		}
	}
}

func TestEscapeCancelsRequestAndIgnoresLateReply(t *testing.T) {
	var cancelled bool
	m := model{
		ctx: context.Background(),
		chat: chatFunc(func(ctx context.Context, prompt string) (domain.Message, error) {
			if prompt == "first" {
				cancelled = ctx.Err() == context.Canceled
			}
			return domain.Message{Role: domain.RoleAssistant, Content: "reply to " + prompt}, nil
		}),
		input:  textinput.New(),
		output: viewport.New(),
	}
	m.resize(80, 24)
	m.input.SetValue("first")
	updated, first := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(model)
	updated, _ = m.Update(chunkMsg{requestID: m.requestID, text: "partial answer"})
	m = updated.(model)
	if !strings.Contains(m.output.GetContent(), "partial answer") {
		t.Fatal("streamed content must be visible before the final reply")
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = updated.(model)
	if cmd != nil || m.cancelRequest != nil || m.status != "Запрос отменён" || m.partial != "" {
		t.Fatal("Escape should cancel the request and keep the TUI open")
	}

	m.input.SetValue("second")
	updated, second := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(model)
	updated, _ = m.Update(first())
	m = updated.(model)
	if !cancelled || m.cancelRequest == nil || len(m.messages) != 2 {
		t.Fatal("late response from a cancelled request must be ignored")
	}
	updated, _ = m.Update(second())
	m = updated.(model)
	if m.cancelRequest != nil || len(m.messages) != 3 || m.messages[2].Content != "reply to second" {
		t.Fatal("a new request must succeed after cancellation")
	}
}

func TestAssistantLabelUsesModelName(t *testing.T) {
	m := model{
		modelName: "qwen-local",
		input:     textinput.New(), output: viewport.New(),
		messages: []domain.Message{{Role: domain.RoleAssistant, Model: "ollama_chat/qwen3.5:9b-q4_K_M", Content: "answer"}},
		partial:  "next answer", partialModel: "ollama_chat/qwen3.5:9b-q4_K_M",
	}
	m.resize(80, 24)
	m.refresh()
	content := m.output.GetContent()
	if strings.Count(content, "qwen3.5:9b-q4_K_M") != 2 || strings.Contains(content, "qwen-local") || strings.Contains(content, "jur4ik") {
		t.Fatalf("unexpected assistant labels: %s", content)
	}
	r, g, b, _ := assistantLabel.GetForeground().RGBA()
	if r != 0xffff || g != 0xffff || b != 0xffff {
		t.Fatal("assistant label must be white")
	}
}

func TestErrorsAppearInConversation(t *testing.T) {
	m := model{ctx: context.Background(), chat: chatFunc(func(context.Context, string) (domain.Message, error) {
		return domain.Message{}, errors.New("context budget exceeded")
	}), input: textinput.New(), output: viewport.New()}
	m.resize(80, 24)
	m.input.SetValue("hello")
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(model)
	updated, _ = m.Update(cmd())
	m = updated.(model)
	content := m.output.GetContent()
	if !strings.Contains(content, "hello") || !strings.Contains(content, "Ошибка") || !strings.Contains(content, "context budget exceeded") {
		t.Fatalf("missing error in conversation: %s", content)
	}
	if m.status != "" {
		t.Fatalf("error remained in footer: %s", m.status)
	}
}

func TestContextStatusAppearsDuringRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := model{ctx: ctx, input: textinput.New(), output: viewport.New(), cancelRequest: cancel, requestID: 1}
	m.resize(100, 24)
	updated, _ := m.Update(chunkMsg{requestID: 1, status: "Подготовка контекста"})
	m = updated.(model)
	if !strings.Contains(m.View().Content, "Подготовка контекста") {
		t.Fatal("context status is not visible")
	}
}

func TestSessionHistoryAndSwitching(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	if _, err = store.Load(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	original := []domain.Message{{Role: domain.RoleUser, Content: "old question"}, {Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "id", Name: "tool", Arguments: `{}`}}}, {Role: domain.RoleTool, ToolCallID: "id", Content: "internal tool output"}, {Role: domain.RoleAssistant, Content: "old answer"}}
	if err = store.Append(ctx, "old", original); err != nil {
		t.Fatal(err)
	}
	chat := controller.NewChat(nil, domain.EffortNone, tools.NewRegistry(), 2)
	if err = chat.SetPersistence(ctx, store, "old"); err != nil {
		t.Fatal(err)
	}
	session, history := chat.History()
	m := model{ctx: ctx, chat: chat, input: textinput.New(), output: viewport.New(), sessionID: session, messages: visibleHistory(history)}
	m.resize(80, 24)
	m.refresh()
	if !strings.Contains(m.output.GetContent(), "old question") || !strings.Contains(m.output.GetContent(), "old answer") || strings.Contains(m.output.GetContent(), "internal tool output") {
		t.Fatalf("unexpected history %s", m.output.GetContent())
	}
	if !m.handleSessionCommand(chat, "/new") || m.sessionID == "old" || strings.Contains(m.messages[0].Content, "old answer") {
		t.Fatal("new session did not replace history")
	}
	newID := m.sessionID
	if !m.handleSessionCommand(chat, "/session old") || m.sessionID != "old" || !strings.Contains(m.messages[0].Content, "old question") {
		t.Fatal("old session not restored")
	}
	if !m.handleSessionCommand(chat, "/sessions") || !strings.Contains(m.messages[len(m.messages)-1].Content, newID) {
		t.Fatal("new session absent from list")
	}
	if !m.handleSessionCommand(chat, "/session missing") || m.sessionID != "old" {
		t.Fatal("invalid session changed current session")
	}
}
