package instructions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadAgents(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{filepath.Join(root, "AGENTS.md"): "root rule", filepath.Join(dir, "AGENTS.md"): "local rule"} {
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := LoadAgents(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "root rule") || !strings.Contains(got, "local rule") || strings.Index(got, "root rule") > strings.Index(got, "local rule") {
		t.Fatalf("unexpected instructions: %s", got)
	}
	if _, err := LoadAgents(dir, root); err == nil {
		t.Fatal("accepted directory outside root")
	}
}
