package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/skills"
)

type LoadSkill struct{ Root string }

func (LoadSkill) Definition() domain.ToolDefinition {
	return domain.ToolDefinition{Name: "load_skill", Description: "Load the complete instructions of an available skill by name before using it.", Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"],"additionalProperties":false}`)}
}
func (t LoadSkill) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var args struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || args.Name == "" {
		return "", fmt.Errorf("skill name is required")
	}
	found, err := skills.Discover(t.Root)
	if err != nil {
		return "", err
	}
	for _, skill := range found {
		if skill.Name == args.Name {
			b, err := os.ReadFile(skill.Path)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Skill file: %s\n%s", skill.Path, b), nil
		}
	}
	return "", fmt.Errorf("skill %q not found", args.Name)
}
