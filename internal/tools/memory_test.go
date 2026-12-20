package tools_test

import (
	"context"
	"encoding/json"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
	"testing"
)

type captureMemory struct{ session string }

func (s *captureMemory) SaveMemory(_ context.Context, id, _, _ string, _ []float64) error {
	s.session = id
	return nil
}

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(context.Context, string, string) ([]float64, error) {
	return []float64{1}, nil
}
func TestMemoryUsesActiveSession(t *testing.T) {
	s := &captureMemory{}
	tool := tools.SaveMemory{Store: s, Embedder: fakeEmbedder{}, Session: "initial", Model: "embed"}
	ctx := domain.WithSession(context.Background(), "new-session")
	if _, err := tool.Execute(ctx, json.RawMessage(`{"content":"fact"}`)); err != nil {
		t.Fatal(err)
	}
	if s.session != "new-session" {
		t.Fatalf("session: %s", s.session)
	}
}
