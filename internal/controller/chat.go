package controller

import (
	"context"
	"sync"
	"time"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type CompletionClient interface {
	Complete(ctx context.Context, messages []domain.Message) (domain.Message, error)
}

type Chat struct {
	client  CompletionClient
	mu      sync.Mutex
	history []domain.Message
}

func NewChat(client CompletionClient) *Chat {
	return &Chat{client: client}
}

func (c *Chat) Send(ctx context.Context, prompt string) (domain.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Message{}, err
	}

	messages := append(c.history, domain.Message{Role: domain.RoleUser, Content: prompt})
	reply, err := c.client.Complete(ctx, messages)
	if err != nil {
		return domain.Message{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Message{}, err
	}
	c.history = append(messages, reply)
	return reply, nil
}

type StubChat struct{}

func (StubChat) Send(ctx context.Context, prompt string) (domain.Message, error) {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return domain.Message{}, ctx.Err()
	case <-timer.C:
	}
	return domain.Message{
		Role:    domain.RoleAssistant,
		Content: "Ответ-заглушка. Вы написали: " + prompt,
	}, nil
}
