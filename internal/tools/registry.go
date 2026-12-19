package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"sync"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

var toolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type registeredTool struct {
	definition domain.ToolDefinition
	tool       domain.Tool
}

type Registry struct {
	mu    sync.RWMutex
	tools map[string]registeredTool
}

func NewRegistry() *Registry {
	return &Registry{}
}

func (r *Registry) Register(tool domain.Tool) error {
	if tool == nil {
		return fmt.Errorf("tool is nil")
	}
	definition := tool.Definition()
	if !toolName.MatchString(definition.Name) {
		return fmt.Errorf("invalid tool name %q", definition.Name)
	}
	if len(definition.Parameters) == 0 {
		definition.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	var schema map[string]json.RawMessage
	if err := json.Unmarshal(definition.Parameters, &schema); err != nil || schema == nil {
		return fmt.Errorf("tool %q must have a JSON object schema", definition.Name)
	}
	definition.Parameters = bytes.Clone(definition.Parameters)

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tools[definition.Name]; exists {
		return fmt.Errorf("tool %q is already registered", definition.Name)
	}
	if r.tools == nil {
		r.tools = make(map[string]registeredTool)
	}
	r.tools[definition.Name] = registeredTool{definition: definition, tool: tool}
	return nil
}

func (r *Registry) Definitions() []domain.ToolDefinition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	definitions := make([]domain.ToolDefinition, 0, len(r.tools))
	for _, entry := range r.tools {
		definition := entry.definition
		definition.Parameters = bytes.Clone(definition.Parameters)
		definitions = append(definitions, definition)
	}
	sort.Slice(definitions, func(i, j int) bool {
		return definitions[i].Name < definitions[j].Name
	})
	return definitions
}

func (r *Registry) Execute(ctx context.Context, call domain.ToolCall) (domain.ToolResult, error) {
	result := domain.ToolResult{ToolCallID: call.ID}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if call.ID == "" {
		return result, fmt.Errorf("tool call ID is required")
	}
	r.mu.RLock()
	entry, exists := r.tools[call.Name]
	r.mu.RUnlock()
	if !exists {
		return result, fmt.Errorf("tool %q is not registered", call.Name)
	}

	arguments := bytes.TrimSpace([]byte(call.Arguments))
	if len(arguments) == 0 {
		arguments = []byte(`{}`)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &object); err != nil || object == nil {
		return result, fmt.Errorf("invalid JSON arguments for tool %q", call.Name)
	}
	content, err := entry.tool.Execute(ctx, json.RawMessage(arguments))
	result.Content = content
	return result, err
}
