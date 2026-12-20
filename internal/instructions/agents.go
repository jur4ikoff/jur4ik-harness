package instructions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadAgents loads instructions from root through dir, in increasing priority.
func LoadAgents(root, dir string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("directory %q is outside workspace %q", dir, root)
	}
	dirs := []string{root}
	if rel != "." {
		current := root
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			current = filepath.Join(current, part)
			dirs = append(dirs, current)
		}
	}
	var result strings.Builder
	for _, d := range dirs {
		p := filepath.Join(d, "AGENTS.md")
		b, err := os.ReadFile(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("read %s: %w", p, err)
		}
		fmt.Fprintf(&result, "\n--- %s ---\n%s\n", p, b)
	}
	if result.Len() == 0 {
		return "", nil
	}
	return "Workspace instructions follow in order from root to current directory. More local instructions take precedence when they conflict.\n" + result.String(), nil
}
