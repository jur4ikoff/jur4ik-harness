package controller

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type Chat struct {
	client  domain.LLMProvider
	tools   domain.ToolRegistry
	mu      sync.Mutex
	history []domain.Message
	effort  domain.ReasoningEffort
}

func NewChat(client domain.LLMProvider, effort domain.ReasoningEffort, tools domain.ToolRegistry) *Chat {
	return &Chat{client: client, effort: effort, tools: tools}
}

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
	request := domain.CompletionRequest{Messages: messages, ReasoningEffort: c.effort, Tools: c.tools.Definitions()}
	var response domain.CompletionResponse
	var err error
	if emit == nil {
		response, err = c.client.Complete(ctx, request)
	} else {
		response, err = c.client.Stream(ctx, request, emit)
	}
	if err != nil {
		return domain.Message{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Message{}, err
	}
	if response.Message.Model == "" {
		response.Message.Model = response.Model
	}
	if len(response.Message.ToolCalls) > 0 {
		// Commit the turn when its tool calls have accompanying results.
		return response.Message, nil
	}
	c.history = append(messages, response.Message)
	return response.Message, nil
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
