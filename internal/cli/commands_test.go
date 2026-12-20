package cli

import (
	"context"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

func TestCommandSearchAndSelection(t *testing.T) {
	chat := controller.NewChat(nil, domain.EffortNone, tools.NewRegistry(), agent.DefaultMaxIterations)
	m := model{
		ctx: context.Background(), chat: chat, commands: chat.Commands(),
		input: textinput.New(), output: viewport.New(),
	}
	m.input.Focus()
	m.output.FillHeight = true
	m.resize(80, 24)
	for _, char := range "/ef" {
		updated, _ := m.Update(tea.KeyPressMsg{Code: char, Text: string(char)})
		m = updated.(model)
	}
	if !strings.Contains(m.commandMenu(), "/effort") {
		t.Fatal("typing /ef must show the matching command")
	}
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(model)
	if m.input.Value() != "/effort " || len(m.commandSuggestions()) != 4 {
		t.Fatalf("Tab should complete the command and show arguments: %q", m.input.Value())
	}
	if got := lipgloss.Height(m.View().Content); got > m.height {
		t.Fatalf("command menu overflows terminal: %d > %d", got, m.height)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = updated.(model)
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(model)
	if cmd == nil || m.messages[0].Content != "/effort high" || m.commandMenu() != "" {
		t.Fatal("Enter should submit the selected effort level")
	}
	updated, _ = m.Update(cmd())
	m = updated.(model)
	if !strings.Contains(m.messages[1].Content, "high") || m.input.Value() != "" {
		t.Fatal("selected command did not change the effort and clear the input")
	}

	m.input.SetValue("/effort m")
	m.resize(m.width, m.height)
	if suggestions := m.commandSuggestions(); len(suggestions) != 1 || suggestions[0].value != "/effort medium" {
		t.Fatalf("argument filter returned %+v", suggestions)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = updated.(model)
	if m.commandMenu() != "" || m.input.Value() != "/effort m" {
		t.Fatal("Escape should dismiss the menu and preserve the draft")
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	m = updated.(model)
	if !strings.Contains(m.commandMenu(), "/effort medium") {
		t.Fatal("editing the query must reopen the matching menu")
	}
}

func TestModelCommandOffersConfiguredRoutes(t *testing.T) {
	chat := controller.NewChat(nil, domain.EffortNone, tools.NewRegistry(), agent.DefaultMaxIterations)
	chat.SetModels("qwen-local", []string{"chatgpt-subscription", "qwen-local"})
	m := model{ctx: context.Background(), chat: chat, commands: chat.Commands(), input: textinput.New(), output: viewport.New()}
	m.resize(80, 24)
	m.input.SetValue("/model ")
	suggestions := m.commandSuggestions()
	if len(suggestions) != 2 || suggestions[0].value != "/model chatgpt-subscription" {
		t.Fatalf("unexpected suggestions: %+v", suggestions)
	}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(model)
	if cmd == nil {
		t.Fatal("selection not submitted")
	}
	updated, _ = m.Update(cmd())
	m = updated.(model)
	if !strings.Contains(m.messages[len(m.messages)-1].Content, "chatgpt-subscription") {
		t.Fatal("model selection not applied")
	}
}
