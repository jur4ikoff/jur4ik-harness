package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

const DefaultMaxIterations = 8

var ErrIterationLimit = errors.New("agent iteration limit reached")

type Result struct {
	History []domain.Message
	Reply   domain.Message
}

type Loop struct {
	llmClient     domain.LLMProvider
	tools         domain.ToolRegistry
	maxIterations int
}

func NewLoop(client domain.LLMProvider, tools domain.ToolRegistry, maxIterations int) *Loop {
	return &Loop{llmClient: client, tools: tools, maxIterations: maxIterations}
}

func (l *Loop) Run(ctx context.Context, request domain.CompletionRequest, emit func(domain.StreamChunk)) (Result, error) {
	request.Messages = slices.Clone(request.Messages)
	request.Tools = l.tools.Definitions()
	var result Result

	for iteration := 0; iteration < l.maxIterations; iteration++ {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		var response domain.CompletionResponse
		var err error
		if emit == nil {
			response, err = l.llmClient.Complete(ctx, request)
		} else {
			response, err = l.llmClient.Stream(ctx, request, emit)
		}
		if err != nil {
			return result, err
		}
		if err := ctx.Err(); err != nil {
			return result, err
		}

		message := response.Message
		if message.Model == "" {
			message.Model = response.Model
		}
		if len(message.ToolCalls) == 0 {
			if response.FinishReason == domain.FinishToolCalls {
				return result, fmt.Errorf("model requested tools without tool calls")
			}
			result.Reply = message
			result.History = append(request.Messages, message)
			return result, nil
		}
		if iteration+1 == l.maxIterations {
			break
		}
		if err := validateCalls(message.ToolCalls); err != nil {
			return result, err
		}

		request.Messages = append(request.Messages, message)
		for _, call := range message.ToolCalls {
			toolResult := domain.ToolResult{ToolCallID: call.ID}
			if err := ctx.Err(); err != nil {
				toolResult.Content = "Tool call skipped: task cancelled"
			} else {
				if emit != nil {
					emit(domain.StreamChunk{ToolCall: &call})
				}
				output, err := l.tools.Execute(ctx, call)
				toolResult.Content = output.Content
				if err != nil {
					toolResult.Content = fmt.Sprintf("Tool %q failed: %v\n%s", call.Name, err, output.Content)
				}
			}
			request.Messages = append(request.Messages, toolResult.Message())
		}
		// Keep completed tool batches even if a later request fails or is cancelled.
		result.History = request.Messages
		if err := ctx.Err(); err != nil {
			return result, err
		}
	}
	return result, fmt.Errorf("%w (%d model calls)", ErrIterationLimit, l.maxIterations)
}

func validateCalls(calls []domain.ToolCall) error {
	ids := make(map[string]struct{}, len(calls))
	for _, call := range calls {
		if call.ID == "" {
			return fmt.Errorf("model returned a tool call without an ID")
		}
		if _, exists := ids[call.ID]; exists {
			return fmt.Errorf("model returned duplicate tool call ID %q", call.ID)
		}
		ids[call.ID] = struct{}{}
	}
	return nil
}
