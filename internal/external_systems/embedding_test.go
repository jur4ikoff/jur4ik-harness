package externalsystems

import (
	"context"
	"encoding/json"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChatUsesSelectedModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "selected" {
			t.Errorf("model %q error %v", body.Model, err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer server.Close()
	client := NewLiteLLM(server.URL, "default", "key")
	if _, err := client.Complete(context.Background(), domain.CompletionRequest{Model: "selected"}); err != nil {
		t.Fatal(err)
	}
}
