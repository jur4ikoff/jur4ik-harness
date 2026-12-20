package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

func TestListDirectoryTwoLevels(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "a", "deeper"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"top.txt", "a/child.txt", "a/deeper/hidden.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := (tools.WorkspaceTool{Name: "list_directory", Dir: root}).Execute(context.Background(), json.RawMessage(`{"path":"."}`))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Entries   []string `json:"entries"`
		Truncated bool     `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"a/", "a/child.txt", "a/deeper/", "top.txt"}
	if !reflect.DeepEqual(got.Entries, want) || got.Truncated {
		t.Fatalf("got %+v", got)
	}
}
