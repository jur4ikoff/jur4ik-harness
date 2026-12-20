package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

var invalidNameChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// Adapter exposes an MCP tool through the shared tool interface.
type Adapter struct {
	Client *Client
	Server string
	Tool   Tool
}

func (a Adapter) Definition() domain.ToolDefinition {
	// The digest distinguishes names even if sanitization or truncation collides.
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%s%s", len(a.Server), a.Server, a.Tool.Name)))
	prefix := invalidNameChars.ReplaceAllString(a.Server+"_"+a.Tool.Name, "_")
	if len(prefix) > 38 {
		prefix = prefix[:38]
	}
	schema := a.Tool.InputSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`null`)
	}
	return domain.ToolDefinition{Name: fmt.Sprintf("mcp_%s_%x", prefix, digest[:8]), Description: a.Tool.Description, Parameters: schema}
}
func (a Adapter) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	result, err := a.Client.CallTool(ctx, a.Tool.Name, args)
	if err != nil {
		return "", err
	}
	content, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	if result.IsError {
		return string(content), fmt.Errorf("MCP tool reported an error")
	}
	return string(content), nil
}
