package controller

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type Chat struct {
	client  domain.CompletionClient
	mu      sync.Mutex
	history []domain.Message
	effort  domain.ReasoningEffort
}

func NewChat(client domain.CompletionClient, effort domain.ReasoningEffort) *Chat {
	return &Chat{client: client, effort: effort}
}

func (c *Chat) Send(ctx context.Context, prompt string) (domain.Message, error) {
	return c.send(ctx, prompt, nil)
}

func (c *Chat) Stream(ctx context.Context, prompt string, emit func(string)) (domain.Message, error) {
	return c.send(ctx, prompt, emit)
}

func (c *Chat) send(ctx context.Context, prompt string, emit func(string)) (domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Message{}, err
	}
	if fields := strings.Fields(prompt); len(fields) > 0 && fields[0] == "/effort" {
		return c.effortCommand(fields[1:]), nil
	}

	messages := append(c.history, domain.Message{Role: domain.RoleUser, Content: prompt})
	request := domain.CompletionRequest{Messages: messages, ReasoningEffort: c.effort}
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
