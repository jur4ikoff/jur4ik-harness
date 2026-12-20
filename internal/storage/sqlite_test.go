package storage

import (
	"context"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHistorySurvivesReopenAndIsSeparated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = s.Load(ctx, "one"); err != nil {
		t.Fatal(err)
	}
	want := []domain.Message{{Role: domain.RoleUser, Content: "hello"}, {Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "1", Name: "test", Arguments: `{}`}}}, {Role: domain.RoleTool, ToolCallID: "1", Content: "result"}}
	if err = s.Append(ctx, "one", want); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.Load(ctx, "one")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("history: %+v %v", got, err)
	}
	other, err := s.Load(ctx, "two")
	if err != nil || len(other) != 0 {
		t.Fatalf("other: %+v %v", other, err)
	}
	if err = s.SaveMemory(ctx, "one", "fact", "embedding-model", []float64{1, 2}); err != nil {
		t.Fatal(err)
	}
	var model, vec string
	if err = s.db.QueryRow(`SELECT model,embedding FROM memories WHERE session_id='one'`).Scan(&model, &vec); err != nil || model != "embedding-model" || vec != "[1,2]" {
		t.Fatalf("memory: %s %s %v", model, vec, err)
	}
}
