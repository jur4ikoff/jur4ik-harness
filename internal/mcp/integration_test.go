package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/mcp"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

type fakeModel struct {
	count int
	tool  string
	t     *testing.T
}

func (f *fakeModel) Complete(_ context.Context, r domain.CompletionRequest) (domain.CompletionResponse, error) {
	f.count++
	if f.count == 1 {
		if len(r.Tools) != 1 || r.Tools[0].Name != f.tool || !strings.Contains(string(r.Tools[0].Parameters), "value") {
			f.t.Fatalf("missing tool schema: %+v", r.Tools)
		}
		return domain.CompletionResponse{Message: domain.Message{Role: domain.RoleAssistant, ToolCalls: []domain.ToolCall{{ID: "call", Name: f.tool, Arguments: `{"value":"hello"}`}}}}, nil
	}
	if len(r.Messages) != 3 || r.Messages[2].Role != domain.RoleTool || !strings.Contains(r.Messages[2].Content, "remote hello") {
		f.t.Fatalf("missing tool result: %+v", r.Messages)
	}
	return domain.CompletionResponse{Message: domain.Message{Role: domain.RoleAssistant, Content: "done"}}, nil
}
func (f *fakeModel) Stream(c context.Context, r domain.CompletionRequest, _ func(domain.StreamChunk)) (domain.CompletionResponse, error) {
	return f.Complete(c, r)
}
func TestAgentCallsExternalMCPTool(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(202)
			return
		}
		var result string
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`
		case "tools/list":
			result = `{"tools":[{"name":"echo","description":"remote echo","inputSchema":{"type":"object","properties":{"value":{"type":"string"}}}}]}`
		case "tools/call":
			if !strings.Contains(string(req.Params), `"value":"hello"`) {
				t.Errorf("bad arguments: %s", req.Params)
			}
			result = `{"content":[{"type":"text","text":"remote hello"}]}`
		default:
			t.Errorf("unexpected method %s", req.Method)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	defer server.Close()
	c, err := mcp.NewHTTPClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := c.ListTools(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	adapter := mcp.Adapter{Client: c, Server: "remote", Tool: list[0]}
	registry := tools.NewRegistry()
	if err = registry.Register(adapter); err != nil {
		t.Fatal(err)
	}
	model := &fakeModel{tool: adapter.Definition().Name, t: t}
	result, err := agent.NewLoop(model, registry, 3).Run(ctx, domain.CompletionRequest{Messages: []domain.Message{{Role: domain.RoleUser, Content: "echo hello"}}}, nil)
	if err != nil || result.Reply.Content != "done" || model.count != 2 {
		t.Fatalf("agent: %+v %v", result, err)
	}
}
