package tools

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type CurrentTime struct{}

func (CurrentTime) Definition() domain.ToolDefinition {
	return domain.ToolDefinition{
		Name:        "get_current_time",
		Description: "Return the current date and time in the local timezone, in RFC3339 format.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (CurrentTime) Execute(ctx context.Context, _ json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return time.Now().Format(time.RFC3339), nil
}
