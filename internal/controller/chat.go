package controller

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/instructions"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/skills"
)

type Chat struct {
	loop                      *agent.Loop
	mu                        sync.Mutex
	history                   []domain.Message
	effort                    domain.ReasoningEffort
	workspaceRoot, workingDir string
	skillsRoot                string
}

func NewChat(client domain.LLMProvider, effort domain.ReasoningEffort, tools domain.ToolRegistry, maxIterations int) *Chat {
	return &Chat{loop: agent.NewLoop(client, tools, maxIterations), effort: effort}
}

func (c *Chat) SetWorkspace(root, dir string) { c.workspaceRoot, c.workingDir = root, dir }

func (c *Chat) SetSkillsRoot(root string) { c.skillsRoot = root }

func (c *Chat) Commands() []domain.Command {
	return []domain.Command{{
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
	if fields := strings.Fields(prompt); len(fields) > 0 && fields[0] == "/effort" {
		return c.effortCommand(fields[1:]), nil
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
	request := domain.CompletionRequest{Messages: messages, ReasoningEffort: c.effort}
	result, err := c.loop.Run(ctx, request, emit)
	if result.History != nil {
		if hasInstructions {
			result.History = result.History[1:]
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
