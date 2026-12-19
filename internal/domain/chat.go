package domain

import "context"

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Message struct {
	Role    Role
	Content string
}

type Chat interface {
	Send(ctx context.Context, prompt string) (Message, error)
}
