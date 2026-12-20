package cli

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

var (
	blue           = lipgloss.Color("#46f0ff")
	lightBlue      = lipgloss.Color("#BFDBFE")
	muted          = lipgloss.Color("#7cb7bc")
	label          = lipgloss.NewStyle().Bold(true).Foreground(blue)
	assistantLabel = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF"))
	errorLabel     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FF7777"))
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

type chunkMsg struct {
	requestID uint64
	text      string
	model     string
	tool      string
	status    string
}

type model struct {
	ctx              context.Context
	chat             domain.Chat
	modelName        string
	sessionID        string
	input            textinput.Model
	output           viewport.Model
	messages         []domain.Message
	requestID        uint64
	cancelRequest    context.CancelFunc
	emit             func(tea.Msg)
	partial          string
	partialModel     string
	status           string
	commands         []domain.Command
	commandIndex     int
	commandDismissed bool
	width            int
	height           int
}

func Run(ctx context.Context, chat domain.Chat, modelName string) error {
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

	m := model{ctx: ctx, chat: chat, modelName: modelName, input: input, output: output}
	if source, ok := chat.(domain.CommandSource); ok {
		m.commands = source.Commands()
	}
	if sessions, ok := chat.(domain.SessionHistory); ok {
		id, history := sessions.History()
		m.sessionID = id
		m.messages = visibleHistory(history)
		m.commands = append(m.commands, domain.Command{Name: "/sessions", Description: "История сессий"}, domain.Command{Name: "/session", Description: "Переключить сессию"}, domain.Command{Name: "/new", Description: "Новая сессия"})
		m.updateSessionOptions(sessions)
	}
	m.resize(80, 24)
	m.refresh()
	var program *tea.Program
	m.emit = func(msg tea.Msg) { program.Send(msg) }
	program = tea.NewProgram(m, tea.WithContext(ctx))
	_, err := program.Run()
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
				m.partial = ""
				m.partialModel = ""
				m.refresh()
			}
			m.commandDismissed = true
			m.resize(m.width, m.height)
			return m, nil
		}
		if suggestions := m.commandSuggestions(); len(suggestions) > 0 && m.commandMenuRows() > 0 {
			switch msg.String() {
			case "up":
				m.commandIndex = (m.commandIndex + len(suggestions) - 1) % len(suggestions)
				return m, nil
			case "down":
				m.commandIndex = (m.commandIndex + 1) % len(suggestions)
				return m, nil
			case "tab":
				m.completeCommand(m.selectedCommand(suggestions))
				return m, nil
			case "enter":
				selected := m.selectedCommand(suggestions)
				if selected.hasOptions && strings.TrimSpace(m.input.Value()) != selected.value {
					m.completeCommand(selected)
					return m, nil
				}
				m.input.SetValue(selected.value)
			}
		}
		switch msg.String() {
		case "enter":
			prompt := strings.TrimSpace(m.input.Value())
			if prompt == "" || m.cancelRequest != nil {
				return m, nil
			}
			if sessions, ok := m.chat.(domain.SessionHistory); ok {
				if handled := m.handleSessionCommand(sessions, prompt); handled {
					m.input.SetValue("")
					m.commandIndex = 0
					m.commandDismissed = false
					m.resize(m.width, m.height)
					m.refresh()
					return m, nil
				}
			}
			m.messages = append(m.messages, domain.Message{Role: domain.RoleUser, Content: prompt})
			m.input.SetValue("")
			m.commandIndex = 0
			m.commandDismissed = false
			requestCtx, cancel := context.WithCancel(m.ctx)
			m.requestID++
			requestID := m.requestID
			m.cancelRequest = cancel
			m.status = ""
			m.partial = ""
			m.partialModel = ""
			m.resize(m.width, m.height)
			m.refresh()
			return m, func() tea.Msg {
				if streaming, ok := m.chat.(domain.StreamingChat); ok && m.emit != nil {
					message, err := streaming.Stream(requestCtx, prompt, func(chunk domain.StreamChunk) {
						event := chunkMsg{requestID: requestID, text: chunk.Text, model: chunk.Model, status: chunk.Status}
						if chunk.ToolCall != nil {
							event.tool = chunk.ToolCall.Name
						}
						m.emit(event)
					})
					return replyMsg{requestID: requestID, message: message, err: err}
				}
				message, err := m.chat.Send(requestCtx, prompt)
				return replyMsg{requestID: requestID, message: message, err: err}
			}
		case "up", "down", "pgup", "pgdown":
			var cmd tea.Cmd
			m.output, cmd = m.output.Update(msg)
			return m, cmd
		}
	case chunkMsg:
		if m.cancelRequest != nil && msg.requestID == m.requestID {
			if msg.status != "" {
				m.status = msg.status
			} else if msg.tool != "" {
				m.partial = ""
				m.partialModel = ""
				m.status = "Инструмент: " + msg.tool
			} else {
				m.status = ""
				m.partial += msg.text
				if msg.model != "" {
					m.partialModel = msg.model
				}
			}
			m.refresh()
		}
		return m, nil
	case replyMsg:
		if m.cancelRequest == nil || msg.requestID != m.requestID {
			return m, nil
		}
		m.cancelRequest()
		m.cancelRequest = nil
		m.partial = ""
		m.partialModel = ""
		m.status = ""
		if msg.err != nil {
			m.messages = append(m.messages, domain.Message{Role: domain.Role("error"), Content: msg.err.Error()})
		} else {
			m.messages = append(m.messages, msg.message)
		}
		m.refresh()
		m.resize(m.width, m.height)
		return m, nil
	}

	previous := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != previous {
		m.commandIndex = 0
		m.commandDismissed = false
		m.resize(m.width, m.height)
	}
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
	menuHeight := 0
	if menu := m.commandMenu(); menu != "" {
		menuHeight = lipgloss.Height(menu)
	}
	m.output.SetHeight(max(1, height-headerHeight-menuHeight-4))
	if atBottom {
		m.output.GotoBottom()
	}
}

func (m *model) refresh() {
	var lines []string
	for _, message := range m.messages {
		name := label.Render("Вы")
		if message.Role == domain.RoleAssistant {
			name = assistantLabel.Render(m.assistantName(message.Model))
		} else if message.Role == domain.Role("error") {
			name = errorLabel.Render("Ошибка")
		}
		lines = append(lines, name+"\n"+message.Content)
	}
	if m.partial != "" {
		lines = append(lines, assistantLabel.Render(m.assistantName(m.partialModel))+"\n"+m.partial)
	}
	m.output.SetContent(strings.Join(lines, "\n\n"))
	m.output.GotoBottom()
}

func (m model) assistantName(name string) string {
	if name == "" {
		name = m.modelName
	}
	if name == "" {
		return "Ассистент"
	}
	return strings.TrimPrefix(strings.TrimPrefix(name, "ollama_chat/"), "ollama/")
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
	help := "Enter отправить   / команды   ↑↓ история   Ctrl+C выход"
	menu := m.commandMenu()
	if m.cancelRequest != nil {
		help = "Ожидание ответа...   Esc отменить"
		if m.status != "" {
			help = m.status + "   Esc отменить"
		}
	} else if menu != "" {
		help = "↑↓ выбрать   Tab дополнить   Enter подтвердить   Esc закрыть"
	} else if m.status != "" {
		help = m.status + "   Enter отправить   Ctrl+C выход"
	}
	footer := lipgloss.NewStyle().Foreground(muted).MaxWidth(m.width).Render(help)
	content := lipgloss.NewStyle().Padding(0, 1).Render(m.output.View())
	parts := []string{content}
	if menu != "" {
		parts = append(parts, menu)
	}
	parts = append(parts, input, footer)
	if header != "" {
		parts = append([]string{header}, parts...)
	}
	view := tea.NewView(strings.Join(parts, "\n"))
	view.AltScreen = true
	view.WindowTitle = "jur4ik"
	return view
}

// visibleHistory excludes tool protocol messages and empty tool-call messages.
func visibleHistory(history []domain.Message) []domain.Message {
	var result []domain.Message
	for _, msg := range history {
		if (msg.Role == domain.RoleUser || msg.Role == domain.RoleAssistant) && strings.TrimSpace(msg.Content) != "" {
			result = append(result, msg)
		}
	}
	return result
}
func (m *model) updateSessionOptions(service domain.SessionHistory) {
	sessions, err := service.Sessions(m.ctx)
	if err != nil {
		return
	}
	for i := range m.commands {
		if m.commands[i].Name == "/session" {
			options := make([]domain.CommandOption, 0, len(sessions))
			for _, s := range sessions {
				options = append(options, domain.CommandOption{Value: s.ID, Description: fmt.Sprintf("сообщений: %d", s.MessageCount)})
			}
			m.commands[i].Options = options
			return
		}
	}
}
func (m *model) handleSessionCommand(service domain.SessionHistory, prompt string) bool {
	fields := strings.Fields(prompt)
	if len(fields) == 0 {
		return false
	}
	if fields[0] != "/sessions" && fields[0] != "/session" && fields[0] != "/new" {
		return false
	}
	show := func(role domain.Role, text string) {
		m.messages = append(m.messages, domain.Message{Role: role, Content: text})
	}
	switch fields[0] {
	case "/sessions":
		show(domain.RoleUser, prompt)
		if len(fields) != 1 {
			show(domain.RoleAssistant, "Использование: /sessions")
			return true
		}
		sessions, err := service.Sessions(m.ctx)
		if err != nil {
			show(domain.Role("error"), err.Error())
			return true
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Текущая сессия: %s\nСессии:", m.sessionID)
		for _, session := range sessions {
			marker := ""
			if session.ID == m.sessionID {
				marker = " (текущая)"
			}
			fmt.Fprintf(&b, "\n%s%s — сообщений: %d", session.ID, marker, session.MessageCount)
		}
		b.WriteString("\nПереключение: /session <идентификатор>; новая сессия: /new")
		show(domain.RoleAssistant, b.String())
	case "/session":
		if len(fields) != 2 {
			show(domain.RoleUser, prompt)
			show(domain.RoleAssistant, "Использование: /session <идентификатор>")
			return true
		}
		history, err := service.SwitchSession(m.ctx, fields[1])
		if err != nil {
			show(domain.RoleUser, prompt)
			show(domain.Role("error"), err.Error())
			return true
		}
		m.sessionID = fields[1]
		m.messages = visibleHistory(history)
		show(domain.RoleAssistant, "Открыта сессия: "+m.sessionID)
		m.updateSessionOptions(service)
	case "/new":
		if len(fields) != 1 {
			show(domain.RoleUser, prompt)
			show(domain.RoleAssistant, "Использование: /new")
			return true
		}
		id, err := service.NewSession(m.ctx)
		if err != nil {
			show(domain.RoleUser, prompt)
			show(domain.Role("error"), err.Error())
			return true
		}
		m.sessionID = id
		m.messages = nil
		show(domain.RoleAssistant, "Создана сессия: "+id)
		m.updateSessionOptions(service)
	}
	return true
}
