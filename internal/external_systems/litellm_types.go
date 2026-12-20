package externalsystems

import (
	"encoding/json"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type chatMessage struct {
	Role             domain.Role    `json:"role"`
	Content          string         `json:"content"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitempty"`
}

type chatToolCall struct {
	Index    int          `json:"index,omitempty"`
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function functionCall `json:"function"`
}

type functionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

type functionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

type chatTool struct {
	Type     string             `json:"type"`
	Function functionDefinition `json:"function"`
}

type chatRequest struct {
	MaxTokens       int                    `json:"max_tokens,omitempty"`
	Model           string                 `json:"model"`
	Messages        []chatMessage          `json:"messages"`
	Tools           []chatTool             `json:"tools,omitempty"`
	Stream          bool                   `json:"stream"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoning_effort,omitempty"`
	StreamOptions   map[string]bool        `json:"stream_options,omitempty"`
}

type chatChoice struct {
	Index        int                 `json:"index"`
	Message      chatMessage         `json:"message"`
	Delta        chatMessage         `json:"delta"`
	FinishReason domain.FinishReason `json:"finish_reason"`
}

type chatResponse struct {
	ID      string       `json:"id"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
	Usage   *chatUsage   `json:"usage"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type chatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
	PromptDetails    struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *chatUsage) domainUsage() *domain.Usage {
	if u == nil {
		return nil
	}
	return &domain.Usage{
		PromptTokens:     u.PromptTokens,
		CompletionTokens: u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
		CachedTokens:     u.PromptDetails.CachedTokens,
		ReasoningTokens:  u.CompletionDetails.ReasoningTokens,
	}
}

func encodeMessage(message domain.Message) chatMessage {
	result := chatMessage{
		Role:             message.Role,
		Content:          message.Content,
		ReasoningContent: message.ReasoningContent,
		ToolCallID:       message.ToolCallID,
	}
	for _, call := range message.ToolCalls {
		result.ToolCalls = append(result.ToolCalls, chatToolCall{
			ID: call.ID, Type: "function",
			Function: functionCall{Name: call.Name, Arguments: call.Arguments},
		})
	}
	return result
}

func decodeMessage(message chatMessage) domain.Message {
	result := domain.Message{
		Role:             domain.RoleAssistant,
		Content:          message.Content,
		ReasoningContent: message.ReasoningContent,
		ToolCallID:       message.ToolCallID,
	}
	for _, call := range message.ToolCalls {
		result.ToolCalls = append(result.ToolCalls, domain.ToolCall{
			ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments,
		})
	}
	return result
}

func encodeTool(tool domain.ToolDefinition) chatTool {
	parameters := tool.Parameters
	if len(parameters) == 0 {
		parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return chatTool{
		Type: "function",
		Function: functionDefinition{
			Name: tool.Name, Description: tool.Description, Parameters: parameters,
		},
	}
}
