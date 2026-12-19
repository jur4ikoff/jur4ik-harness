package externalsystems_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/external_systems"
)

func TestChatSendsMessagesThroughLiteLLM(t *testing.T) {
	type request struct {
		Model    string           `json:"model"`
		Messages []domain.Message `json:"messages"`
	}
	requests := make(chan request, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Error("missing gateway authorization")
		}
		var payload request
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- payload
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"answer"}}]}`))
	}))
	defer server.Close()
	chat := controller.NewChat(externalsystems.NewLiteLLM(server.URL, "qwen-local", "sk-test"))
	for _, prompt := range []string{"first", "second"} {
		reply, err := chat.Send(context.Background(), prompt)
		if err != nil || reply.Content != "answer" || reply.Role != domain.RoleAssistant {
			t.Fatalf("unexpected reply: %+v, %v", reply, err)
		}
	}
	first, second := <-requests, <-requests
	if first.Model != "qwen-local" || len(first.Messages) != 1 || first.Messages[0].Content != "first" {
		t.Fatalf("unexpected first request: %+v", first)
	}
	if len(second.Messages) != 3 || second.Messages[1].Role != domain.RoleAssistant || second.Messages[2].Content != "second" {
		t.Fatalf("second request is missing history: %+v", second)
	}
}
