package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type WorkspaceTool struct{ Name, Dir string }

func (t WorkspaceTool) Definition() domain.ToolDefinition {
	schemas := map[string]string{
		"read_file":      `{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`,
		"write_file":     `{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"],"additionalProperties":false}`,
		"edit_file":      `{"type":"object","properties":{"path":{"type":"string"},"old_text":{"type":"string"},"new_text":{"type":"string"}},"required":["path","old_text","new_text"],"additionalProperties":false}`,
		"list_directory": `{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`,
		"shell":          `{"type":"object","properties":{"command":{"type":"string"}},"required":["command"],"additionalProperties":false}`,
	}
	descriptions := map[string]string{"read_file": "Read a file.", "write_file": "Write or create a file, replacing its contents.", "edit_file": "Replace one unique occurrence of old_text in a file.", "list_directory": "List directory entries recursively up to two levels, with a limit of 1000 entries.", "shell": "Run a shell command in the working directory; return stdout, stderr and exit code."}
	return domain.ToolDefinition{Name: t.Name, Description: descriptions[t.Name], Parameters: json.RawMessage(schemas[t.Name])}
}

func (t WorkspaceTool) Execute(ctx context.Context, raw json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return "", fmt.Errorf("invalid arguments")
	}
	get := func(key string) (string, error) {
		v, ok := args[key]
		if !ok {
			return "", fmt.Errorf("%s is required", key)
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil || string(v) == "null" {
			return "", fmt.Errorf("%s must be a string", key)
		}
		return s, nil
	}
	if t.Name == "shell" {
		command, err := get("command")
		if err != nil {
			return "", err
		}
		if command == "" {
			return "", fmt.Errorf("command is required")
		}
		commandCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(commandCtx, "sh", "-c", command)
		cmd.Dir = t.Dir
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err = cmd.Run()
		code := 0
		if err != nil {
			if commandCtx.Err() != nil {
				return "", commandCtx.Err()
			}
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			} else {
				return "", err
			}
		}
		result, _ := json.Marshal(map[string]any{"stdout": stdout.String(), "stderr": stderr.String(), "exit_code": code})
		return string(result), nil
	}
	path, err := get("path")
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(t.Dir, path)
	}
	switch t.Name {
	case "read_file":
		b, err := os.ReadFile(path)
		return string(b), err
	case "write_file":
		content, err := get("content")
		if err != nil {
			return "", err
		}
		if err = os.WriteFile(path, []byte(content), 0666); err != nil {
			return "", err
		}
		return "File written", nil
	case "edit_file":
		old, err := get("old_text")
		if err != nil {
			return "", err
		}
		replacement, err := get("new_text")
		if err != nil {
			return "", err
		}
		if old == "" {
			return "", fmt.Errorf("old_text must not be empty")
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if strings.Count(string(b), old) != 1 {
			return "", fmt.Errorf("old_text must occur exactly once")
		}
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		if err = os.WriteFile(path, []byte(strings.Replace(string(b), old, replacement, 1)), info.Mode().Perm()); err != nil {
			return "", err
		}
		return "File edited", nil
	case "list_directory":
		names := make([]string, 0)
		truncated := false
		var walk func(string, string, int) error
		walk = func(dir, prefix string, depth int) error {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if err := ctx.Err(); err != nil {
					return err
				}
				if len(names) == 1000 {
					truncated = true
					return nil
				}
				relative := filepath.Join(prefix, entry.Name())
				name := filepath.ToSlash(relative)
				if entry.IsDir() {
					name += "/"
				}
				names = append(names, name)
				if entry.IsDir() && depth < 2 {
					if err := walk(filepath.Join(dir, entry.Name()), relative, depth+1); err != nil {
						return err
					}
					if truncated {
						return nil
					}
				}
			}
			return nil
		}
		if err := walk(path, "", 1); err != nil {
			return "", err
		}
		b, err := json.Marshal(struct {
			Entries   []string `json:"entries"`
			Truncated bool     `json:"truncated"`
		}{names, truncated})
		return string(b), err
	default:
		return "", fmt.Errorf("unknown workspace tool %q", t.Name)
	}
}
