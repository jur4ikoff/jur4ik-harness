package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/instructions"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/skills"
)

type HistoryStore interface {
	Load(context.Context, string) ([]domain.Message, error)
	Append(context.Context, string, []domain.Message) error
	Sessions(context.Context) ([]domain.SessionInfo, error)
}

func (c *Chat) SetPersistence(ctx context.Context, store HistoryStore, session string) error {
	history, err := store.Load(ctx, session)
	if err != nil {
		return err
	}
	c.store = store
	c.session = session
	c.history = history
	return nil
}
func (c *Chat) SetContextManager(prepare func(context.Context, domain.CompletionRequest) (domain.CompletionRequest, error)) {
	c.loop.SetPrepare(prepare)
}

type Chat struct {
	loop                      *agent.Loop
	mu                        sync.Mutex
	history                   []domain.Message
	effort                    domain.ReasoningEffort
	workspaceRoot, workingDir string
	skillsRoot                string
	store                     HistoryStore
	session                   string
	awaitReady                func(context.Context) error
	model                     string
	models                    []string
}

func NewChat(client domain.LLMProvider, effort domain.ReasoningEffort, tools domain.ToolRegistry, maxIterations int) *Chat {
	return &Chat{loop: agent.NewLoop(client, tools, maxIterations), effort: effort}
}

func (c *Chat) SetWorkspace(root, dir string) { c.workspaceRoot, c.workingDir = root, dir }

func (c *Chat) SetReadyWaiter(wait func(context.Context) error) { c.awaitReady = wait }

func (c *Chat) SetSkillsRoot(root string) { c.skillsRoot = root }

func (c *Chat) SetModels(current string, names []string) {
	c.model = current
	c.models = append([]string(nil), names...)
}

func (c *Chat) Commands() []domain.Command {
	modelOptions := make([]domain.CommandOption, 0, len(c.models))
	for _, name := range c.models {
		modelOptions = append(modelOptions, domain.CommandOption{Value: name, Description: "Модель LiteLLM"})
	}
	return []domain.Command{{Name: "/model", Description: "Выбор модели", Options: modelOptions}, {
		Name: "/effort", Description: "Уровень рассуждений модели",
		Options: []domain.CommandOption{
			{Value: string(domain.EffortNone), Description: "Без рассуждений"},
			{Value: string(domain.EffortLow), Description: "Низкий уровень"},
			{Value: string(domain.EffortMedium), Description: "Средний уровень"},
			{Value: string(domain.EffortHigh), Description: "Высокий уровень"},
		},
	}}
}

func (c *Chat) Send(ctx context.Context, prompt string) (domain.Message, error) {
	return c.send(ctx, prompt, nil)
}

func (c *Chat) Stream(ctx context.Context, prompt string, emit func(domain.StreamChunk)) (domain.Message, error) {
	return c.send(ctx, prompt, emit)
}

func (c *Chat) send(ctx context.Context, prompt string, emit func(domain.StreamChunk)) (domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Message{}, err
	}
	if fields := strings.Fields(prompt); len(fields) > 0 {
		switch fields[0] {
		case "/effort":
			return c.effortCommand(fields[1:]), nil
		case "/model":
			return c.modelCommand(fields[1:]), nil
		}
	}

	if c.awaitReady != nil {
		if err := c.awaitReady(ctx); err != nil {
			return domain.Message{}, err
		}
	}

	messages := append(c.history, domain.Message{Role: domain.RoleUser, Content: prompt})
	hasInstructions := false
	if c.workspaceRoot != "" {
		content, err := instructions.LoadAgents(c.workspaceRoot, c.workingDir)
		if err != nil {
			return domain.Message{}, err
		}
		if content != "" {
			messages = append([]domain.Message{{Role: domain.RoleSystem, Content: content}}, messages...)
			hasInstructions = true
		}
	}
	if c.skillsRoot != "" {
		available, err := skills.Discover(c.skillsRoot)
		if err != nil {
			return domain.Message{}, err
		}
		if len(available) > 0 {
			var catalog strings.Builder
			catalog.WriteString("Available skills. Call load_skill to read full instructions before using a skill; resolve relative paths from its SKILL.md directory.\n")
			for _, skill := range available {
				fmt.Fprintf(&catalog, "- %s: %s (file: %s)\n", skill.Name, skill.Description, skill.Path)
			}
			if hasInstructions {
				messages[0].Content += "\n" + catalog.String()
			} else {
				messages = append([]domain.Message{{Role: domain.RoleSystem, Content: catalog.String()}}, messages...)
				hasInstructions = true
			}
		}
	}
	if c.store != nil {
		user := domain.Message{Role: domain.RoleUser, Content: prompt}
		if err := c.store.Append(ctx, c.session, []domain.Message{user}); err != nil {
			return domain.Message{}, fmt.Errorf("save message: %w", err)
		}
		c.history = append(c.history, user)
	}
	request := domain.CompletionRequest{Messages: messages, ReasoningEffort: c.effort, Model: c.model}
	result, err := c.loop.Run(domain.WithSession(ctx, c.session), request, emit)
	if result.History != nil {
		if hasInstructions {
			result.History = result.History[1:]
		}
		previous := len(c.history)
		if c.store == nil {
			previous = 0
		}
		if c.store != nil && len(result.History) > previous {
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			saveErr := c.store.Append(saveCtx, c.session, result.History[previous:])
			cancel()
			if saveErr != nil {
				return domain.Message{}, fmt.Errorf("save conversation: %w", saveErr)
			}
		}
		c.history = result.History
	}
	if err != nil {
		return domain.Message{}, err
	}
	return result.Reply, nil
}

func (c *Chat) effortCommand(args []string) domain.Message {
	const usage = "Использование: /effort [none|low|medium|high]"
	message := domain.Message{Role: domain.RoleAssistant}
	switch len(args) {
	case 0:
		message.Content = fmt.Sprintf("Текущий effort: %s\n%s", c.effort, usage)
	case 1:
		effort, err := domain.ParseReasoningEffort(args[0])
		if err != nil {
			message.Content = usage
			return message
		}
		c.effort = effort
		message.Content = fmt.Sprintf("Effort установлен: %s", c.effort)
	default:
		message.Content = usage
	}
	return message
}

func (c *Chat) modelCommand(args []string) domain.Message {
	message := domain.Message{Role: domain.RoleAssistant}
	if len(args) == 0 {
		message.Content = fmt.Sprintf("Текущая модель: %s\nДоступные модели: %s\nИспользование: /model <имя>", c.model, strings.Join(c.models, ", "))
		return message
	}
	if len(args) == 1 {
		for _, name := range c.models {
			if name == args[0] {
				c.model = name
				message.Content = "Модель установлена: " + name
				return message
			}
		}
	}
	message.Content = "Неизвестная модель. Доступные модели: " + strings.Join(c.models, ", ")
	return message
}

func (c *Chat) History() (string, []domain.Message) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.session, append([]domain.Message(nil), c.history...)
}
func (c *Chat) Sessions(ctx context.Context) ([]domain.SessionInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil {
		return nil, fmt.Errorf("история сессий недоступна")
	}
	return c.store.Sessions(ctx)
}
func (c *Chat) SwitchSession(ctx context.Context, id string) ([]domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil {
		return nil, fmt.Errorf("история сессий недоступна")
	}
	sessions, err := c.store.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	found := false
	for _, session := range sessions {
		if session.ID == id {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("сессия %q не найдена", id)
	}
	history, err := c.store.Load(ctx, id)
	if err != nil {
		return nil, err
	}
	c.session = id
	c.history = history
	return append([]domain.Message(nil), history...), nil
}
func (c *Chat) NewSession(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil {
		return "", fmt.Errorf("история сессий недоступна")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(random[:])
	history, err := c.store.Load(ctx, id)
	if err != nil {
		return "", err
	}
	c.session = id
	c.history = history
	return id, nil
}
