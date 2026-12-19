package cli

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

var (
	blue      = lipgloss.Color("#46f0ff")
	lightBlue = lipgloss.Color("#BFDBFE")
	muted     = lipgloss.Color("#7cb7bc")
	label     = lipgloss.NewStyle().Bold(true).Foreground(blue)
)

const logo = `     _              _  _   _ _
    (_) _   _ _ __ | || | (_) | __
    | || | | | '__|| || |_| | |/ /
    | || |_| | |   |__   _| |   <
   _/ | \__,_|_|      |_| |_|_|\_\
  |__/`

type replyMsg struct {
	requestID uint64
	message   domain.Message
	err       error
}

type model struct {
	ctx           context.Context
	chat          domain.Chat
	input         textinput.Model
	output        viewport.Model
	messages      []domain.Message
	requestID     uint64
	cancelRequest context.CancelFunc
	status        string
	width         int
	height        int
}

func Run(ctx context.Context, chat domain.Chat) error {
	input := textinput.New()
	input.Prompt = "› "
	input.Placeholder = "Напишите сообщение..."
	styles := input.Styles()
	styles.Focused.Prompt = label
	styles.Focused.Placeholder = lipgloss.NewStyle().Foreground(muted)
	input.SetStyles(styles)
	input.Focus()

	output := viewport.New()
	output.SoftWrap = true
	output.FillHeight = true

	m := model{ctx: ctx, chat: chat, input: input, output: output}
	m.resize(80, 24)
	_, err := tea.NewProgram(m, tea.WithContext(ctx)).Run()
	return err
}

func (m model) Init() tea.Cmd {
	return m.input.Focus()
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			if m.cancelRequest != nil {
				m.cancelRequest()
			}
			return m, tea.Quit
		case "esc":
			if m.cancelRequest != nil {
				m.cancelRequest()
				m.cancelRequest = nil
				m.status = "Запрос отменён"
			}
			return m, nil
		case "enter":
			prompt := strings.TrimSpace(m.input.Value())
			if prompt == "" || m.cancelRequest != nil {
				return m, nil
			}
			m.messages = append(m.messages, domain.Message{Role: domain.RoleUser, Content: prompt})
			m.input.SetValue("")
			requestCtx, cancel := context.WithCancel(m.ctx)
			m.requestID++
			requestID := m.requestID
			m.cancelRequest = cancel
			m.status = ""
			m.resize(m.width, m.height)
			m.refresh()
			return m, func() tea.Msg {
				message, err := m.chat.Send(requestCtx, prompt)
				return replyMsg{requestID: requestID, message: message, err: err}
			}
		case "up", "down", "pgup", "pgdown":
			var cmd tea.Cmd
			m.output, cmd = m.output.Update(msg)
			return m, cmd
		}
	case replyMsg:
		if m.cancelRequest == nil || msg.requestID != m.requestID {
			return m, nil
		}
		m.cancelRequest()
		m.cancelRequest = nil
		if msg.err != nil {
			m.status = msg.err.Error()
		} else {
			m.messages = append(m.messages, msg.message)
		}
		m.refresh()
		return m, nil
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) resize(width, height int) {
	atBottom := m.output.AtBottom()
	m.width, m.height = width, height
	m.input.SetWidth(max(1, width-6))
	m.output.SetWidth(max(1, width-2))
	headerHeight := 0
	if header := m.header(); header != "" {
		headerHeight = lipgloss.Height(header)
	}
	m.output.SetHeight(max(1, height-headerHeight-4))
	if atBottom {
		m.output.GotoBottom()
	}
}

func (m *model) refresh() {
	var lines []string
	for _, message := range m.messages {
		name := "Вы"
		if message.Role == domain.RoleAssistant {
			name = "jur4ik"
		}
		lines = append(lines, label.Render(name)+"\n"+message.Content)
	}
	m.output.SetContent(strings.Join(lines, "\n\n"))
	m.output.GotoBottom()
}

func (m model) header() string {
	if len(m.messages) > 0 {
		return ""
	}
	title := "jur4ik"
	if m.width >= lipgloss.Width(logo)+2 && m.height >= lipgloss.Height(logo)+8 {
		title = logo
	}
	return lipgloss.NewStyle().Bold(true).Foreground(lightBlue).
		Background(lipgloss.Color("#172D4D")).Width(m.width).
		Padding(0, 1).Render(title)
}

func (m model) View() tea.View {
	if m.width < 20 || m.height < 7 {
		return tea.NewView("Увеличьте размер терминала")
	}
	header := m.header()
	input := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(blue).
		Width(m.width-2).Padding(0, 1).Render(m.input.View())
	help := "Enter отправить   ↑↓ история   Ctrl+C выход"
	if m.cancelRequest != nil {
		help = "Ожидание ответа...   Esc отменить"
	} else if m.status != "" {
		help = m.status + "   Enter отправить   Ctrl+C выход"
	}
	footer := lipgloss.NewStyle().Foreground(muted).MaxWidth(m.width).Render(help)
	content := lipgloss.NewStyle().Padding(0, 1).Render(m.output.View())
	parts := []string{content, input, footer}
	if header != "" {
		parts = append([]string{header}, parts...)
	}
	view := tea.NewView(strings.Join(parts, "\n"))
	view.AltScreen = true
	view.WindowTitle = "jur4ik"
	return view
}
