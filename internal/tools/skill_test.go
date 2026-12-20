package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/skills"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

func TestSkillDiscoveryAndLoading(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "example")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: example\ndescription: >\n  A useful\n  example skill.\n---\nFull instructions here.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	found, err := skills.Discover(root)
	if err != nil || len(found) != 1 || found[0].Description != "A useful example skill.\n" {
		t.Fatalf("discovery: %+v %v", found, err)
	}
	result, err := (tools.LoadSkill{Root: root}).Execute(context.Background(), json.RawMessage(`{"name":"example"}`))
	if err != nil || !strings.Contains(result, "Full instructions here.") {
		t.Fatalf("load: %s %v", result, err)
	}
	if _, err := (tools.LoadSkill{Root: root}).Execute(context.Background(), json.RawMessage(`{"name":"../example"}`)); err == nil {
		t.Fatal("unknown skill accepted")
	}
	if got, err := skills.Discover(filepath.Join(root, "missing")); err != nil || len(got) != 0 {
		t.Fatalf("missing root: %v %v", got, err)
	}
}
