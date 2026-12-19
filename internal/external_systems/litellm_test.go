package externalsystems_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/external_systems"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

func TestChatSendsMessagesThroughLiteLLM(t *testing.T) {
	type request struct {
		Model           string                 `json:"model"`
		Messages        []domain.Message       `json:"messages"`
		ReasoningEffort domain.ReasoningEffort `json:"reasoning_effort"`
	}
	requests := make(chan request, 8)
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
		w.Header().Set("x-litellm-model-name", "ollama_chat/qwen3.5:9b-q4_K_M")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"answer"}}]}`))
	}))
	defer server.Close()
	chat := controller.NewChat(externalsystems.NewLiteLLM(server.URL, "qwen-local", "sk-test"), domain.EffortNone, tools.NewRegistry(), agent.DefaultMaxIterations)
	current, err := chat.Send(context.Background(), "/effort")
	if err != nil || !strings.Contains(current.Content, "none") {
		t.Fatalf("initial effort: %+v, %v", current, err)
	}
	for _, prompt := range []string{"first", "second"} {
		if prompt == "second" {
			changed, err := chat.Stream(context.Background(), "/effort high", func(domain.StreamChunk) {})
			if err != nil || !strings.Contains(changed.Content, "high") {
				t.Fatalf("change effort: %+v, %v", changed, err)
			}
			_, _ = chat.Send(context.Background(), "/effort invalid")
		}
		reply, err := chat.Send(context.Background(), prompt)
		if err != nil || reply.Content != "answer" || reply.Role != domain.RoleAssistant || reply.Model != "ollama_chat/qwen3.5:9b-q4_K_M" {
			t.Fatalf("unexpected reply: %+v, %v", reply, err)
		}
	}
	first, second := <-requests, <-requests
	if first.Model != "qwen-local" || first.ReasoningEffort != domain.EffortNone || len(first.Messages) != 1 || first.Messages[0].Content != "first" {
		t.Fatalf("unexpected first request: %+v", first)
	}
	if second.ReasoningEffort != domain.EffortHigh || len(second.Messages) != 3 || second.Messages[1].Role != domain.RoleAssistant || second.Messages[2].Content != "second" {
		t.Fatalf("second request is missing history: %+v", second)
	}
	if len(requests) != 0 {
		t.Fatal("effort commands must be handled locally")
	}
}

func TestLiteLLMStreamDeliversChunks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Stream          bool            `json:"stream"`
			ReasoningEffort string          `json:"reasoning_effort"`
			StreamOptions   map[string]bool `json:"stream_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || !payload.Stream || payload.ReasoningEffort != "none" || !payload.StreamOptions["include_usage"] {
			t.Errorf("unexpected streaming request: %+v, %v", payload, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("x-litellm-model-name", "ollama_chat/qwen3.5:9b-q4_K_M")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hello\"}}]}\n\n"))
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\" world\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	defer server.Close()
	chat := controller.NewChat(externalsystems.NewLiteLLM(server.URL, "qwen-local", "sk-test"), domain.EffortNone, tools.NewRegistry(), agent.DefaultMaxIterations)
	var chunks []string
	reply, err := chat.Stream(context.Background(), "hello", func(chunk domain.StreamChunk) {
		if chunk.Model != "ollama_chat/qwen3.5:9b-q4_K_M" {
			t.Errorf("unexpected chunk model %q", chunk.Model)
		}
		chunks = append(chunks, chunk.Text)
	})
	if err != nil || reply.Content != "Hello world" || reply.Model != "ollama_chat/qwen3.5:9b-q4_K_M" || len(chunks) != 2 || strings.Join(chunks, "") != reply.Content {
		t.Fatalf("unexpected stream: %v, %v, %v", reply, chunks, err)
	}
}

func TestLiteLLMToolCallsAndUsage(t *testing.T) {
	requests := make(chan map[string]any, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		requests <- payload
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-litellm-response-cost", "0.00012")
		if len(payload["messages"].([]any)) == 1 {
			_, _ = w.Write([]byte(`{"id":"request-1","model":"qwen-local","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":null,"tool_calls":[{"id":"call-1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]}}],"usage":{"prompt_tokens":40,"completion_tokens":12,"total_tokens":52,"prompt_tokens_details":{"cached_tokens":5},"completion_tokens_details":{"reasoning_tokens":3}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"file read"}}],"usage":{"prompt_tokens":60,"completion_tokens":2,"total_tokens":62}}`))
	}))
	defer server.Close()
	client := externalsystems.NewLiteLLM(server.URL, "qwen-local", "sk-test")
	request := domain.CompletionRequest{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "Read main.go"}},
		Tools: []domain.ToolDefinition{{
			Name: "read_file", Description: "Read a file",
			Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
		}},
		ReasoningEffort: domain.EffortNone,
	}
	response, err := client.Complete(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if response.FinishReason != domain.FinishToolCalls || len(response.Message.ToolCalls) != 1 {
		t.Fatalf("missing tool call: %+v", response)
	}
	call := response.Message.ToolCalls[0]
	if call.ID != "call-1" || call.Name != "read_file" || call.Arguments != `{"path":"main.go"}` {
		t.Fatalf("unexpected tool call: %+v", call)
	}
	if response.Usage == nil || response.Usage.TotalTokens != 52 || response.Usage.CachedTokens != 5 || response.Usage.ReasoningTokens != 3 || response.CostUSD == nil || *response.CostUSD != 0.00012 {
		t.Fatalf("missing usage or cost: %+v", response)
	}
	initial := <-requests
	tools := initial["tools"].([]any)
	function := tools[0].(map[string]any)["function"].(map[string]any)
	if function["name"] != "read_file" || function["parameters"].(map[string]any)["type"] != "object" {
		t.Fatalf("incorrect tool JSON Schema: %+v", tools)
	}
	request.Messages = append(request.Messages, response.Message, domain.Message{Role: domain.RoleTool, ToolCallID: call.ID, Content: "package main"})
	final, err := client.Complete(context.Background(), request)
	if err != nil || final.Message.Content != "file read" || final.FinishReason != domain.FinishStop {
		t.Fatalf("unexpected final response: %+v, %v", final, err)
	}
	messages := (<-requests)["messages"].([]any)
	assistantCall := messages[1].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	toolResult := messages[2].(map[string]any)
	if assistantCall["id"] != "call-1" || toolResult["role"] != "tool" || toolResult["tool_call_id"] != "call-1" || toolResult["content"] != "package main" {
		t.Fatalf("incorrect tool follow-up: %+v", messages)
	}
}

func TestLiteLLMStreamAssemblesInterleavedToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"id":"stream-1","model":"qwen-local","choices":[{"index":0,"delta":{"reasoning_content":"plan","tool_calls":[{"index":1,"id":"call-b","function":{"name":"read_","arguments":"{\"path\":"}}]}}]}`,
			`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call-a","function":{"name":"list_files","arguments":"{}"}},{"index":1,"function":{"name":"file","arguments":"\"main.go\"}"}}]}}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30}}`,
			`[DONE]`,
		} {
			_, _ = w.Write([]byte("data: " + chunk + "\n\n"))
			w.(http.Flusher).Flush()
		}
	}))
	defer server.Close()
	client := externalsystems.NewLiteLLM(server.URL, "qwen-local", "sk-test")
	response, err := client.Stream(context.Background(), domain.CompletionRequest{
		Messages: []domain.Message{{Role: domain.RoleUser, Content: "Read files"}},
		Tools:    []domain.ToolDefinition{{Name: "list_files"}, {Name: "read_file"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if response.ID != "stream-1" || response.Model != "qwen-local" || response.FinishReason != domain.FinishToolCalls || response.Usage == nil || response.Usage.TotalTokens != 30 {
		t.Fatalf("missing stream metadata: %+v", response)
	}
	calls := response.Message.ToolCalls
	if len(calls) != 2 || calls[0].ID != "call-a" || calls[1].ID != "call-b" || calls[1].Name != "read_file" || calls[1].Arguments != `{"path":"main.go"}` || response.Message.ReasoningContent != "plan" {
		t.Fatalf("incorrectly assembled stream: %+v", response.Message)
	}
	if response.CostUSD != nil {
		t.Fatal("unreported cost must stay unknown")
	}
}

type registeredEcho struct{}

func (registeredEcho) Definition() domain.ToolDefinition {
	return domain.ToolDefinition{
		Name: "echo", Description: "Echo text",
		Parameters: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
	}
}

func (registeredEcho) Execute(_ context.Context, arguments json.RawMessage) (string, error) {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return "", err
	}
	return args.Text, nil
}

func TestChatSendsRegisteredToolDefinitions(t *testing.T) {
	registry := tools.NewRegistry()
	if err := registry.Register(registeredEcho{}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Role       string `json:"role"`
				Content    string `json:"content"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
			Tools []struct {
				Type     string `json:"type"`
				Function struct {
					Name       string          `json:"name"`
					Parameters json.RawMessage `json:"parameters"`
				} `json:"function"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if len(payload.Tools) != 1 || payload.Tools[0].Type != "function" || payload.Tools[0].Function.Name != "echo" || !strings.Contains(string(payload.Tools[0].Function.Parameters), `"text"`) {
			t.Errorf("registry tool definitions are missing: %+v", payload.Tools)
		}
		w.Header().Set("Content-Type", "application/json")
		if len(payload.Messages) > 1 {
			result := payload.Messages[len(payload.Messages)-1]
			if result.Role != "tool" || result.ToolCallID != "call-echo" || result.Content != "hello" {
				t.Errorf("unexpected tool result: %+v", result)
			}
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"Echoed hello"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"call-echo","type":"function","function":{"name":"echo","arguments":"{\"text\":\"hello\"}"}}]}}]}`))
	}))
	defer server.Close()
	chat := controller.NewChat(externalsystems.NewLiteLLM(server.URL, "qwen-local", "sk-test"), domain.EffortNone, registry, agent.DefaultMaxIterations)
	reply, err := chat.Send(context.Background(), "Echo hello")
	if err != nil || reply.Content != "Echoed hello" || len(reply.ToolCalls) != 0 {
		t.Fatalf("agent did not complete the tool round trip: %+v, %v", reply, err)
	}
}
