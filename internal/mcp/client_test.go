package mcp

import (
	"bufio"
	"bytes"
	"strings"

	"context"
	"encoding/json"
	"fmt"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
	"io"
	"os"
	"testing"
	"time"
)

func TestMCPHelper(t *testing.T) {
	if os.Getenv("MCP_HELPER") != "1" {
		return
	}
	scan := bufio.NewScanner(os.Stdin)
	for scan.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scan.Bytes(), &req) != nil {
			os.Exit(2)
		}
		if len(req.ID) == 0 {
			continue
		}
		result := "{}"
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"test","version":"1"}}`
		case "tools/list":
			var p struct {
				Cursor string `json:"cursor"`
			}
			json.Unmarshal(req.Params, &p)
			if p.Cursor == "" {
				result = `{"tools":[{"name":"echo","inputSchema":{"type":"object"}}],"nextCursor":"next"}`
			} else {
				result = `{"tools":[{"name":"second","inputSchema":{"type":"object"}}]}`
			}
		case "tools/call":
			var p struct {
				Name string `json:"name"`
			}
			json.Unmarshal(req.Params, &p)
			if p.Name == "failure" {
				result = `{"content":[{"type":"text","text":"failed details"}],"isError":true}`
			} else {
				result = `{"content":[{"type":"text","text":"ok"}],"isError":false}`
			}
		case "hang":
			continue
		}
		fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}\n", req.ID, result)
	}
	os.Exit(0)
}
func TestClientInitializationListCallAndCancel(t *testing.T) {
	m, err := Start(context.Background(), Config{Servers: map[string]ServerConfig{"test": {Command: os.Args[0], Args: []string{"-test.run=^TestMCPHelper$"}, Env: map[string]string{"MCP_HELPER": "1"}}}}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	c := NewClient(m.Servers["test"])
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := c.ListTools(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "echo" {
		t.Fatalf("list: %+v %v", list, err)
	}
	result, err := c.CallTool(ctx, "echo", json.RawMessage(`{"value":1}`))
	if err != nil || len(result.Content) != 1 || result.IsError {
		t.Fatalf("call: %+v %v", result, err)
	}
	cancelled, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	defer stop()
	if _, err := c.request(cancelled, "hang", map[string]any{}); err != context.DeadlineExceeded {
		t.Fatalf("cancel: %v", err)
	}
}

func TestAdapterRegistry(t *testing.T) {
	m, err := Start(context.Background(), Config{Servers: map[string]ServerConfig{"test": {Command: os.Args[0], Args: []string{"-test.run=^TestMCPHelper$"}, Env: map[string]string{"MCP_HELPER": "1"}}}}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	c := NewClient(m.Servers["test"])
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	schema := json.RawMessage(`{"type":"object","properties":{"value":{"type":"string"}},"required":["value"]}`)
	adapter := Adapter{Client: c, Server: "server", Tool: Tool{Name: "echo", Description: "echo tool", InputSchema: schema}}
	registry := tools.NewRegistry()
	if err := registry.Register(adapter); err != nil {
		t.Fatal(err)
	}
	def := registry.Definitions()[0]
	if !bytes.Equal(def.Parameters, schema) || def.Description != "echo tool" {
		t.Fatalf("definition: %+v", def)
	}
	result, err := registry.Execute(ctx, domain.ToolCall{ID: "id", Name: def.Name, Arguments: `{"value":"hello"}`})
	if err != nil || !strings.Contains(result.Content, "ok") {
		t.Fatalf("result: %+v %v", result, err)
	}
	bad := Adapter{Client: c, Server: "server", Tool: Tool{Name: "failure", InputSchema: schema}}
	content, err := bad.Execute(ctx, json.RawMessage(`{}`))
	if err == nil || !strings.Contains(content, "failed details") {
		t.Fatalf("error result %q %v", content, err)
	}
	other := Adapter{Server: "server_", Tool: Tool{Name: "echo", InputSchema: schema}}
	if other.Definition().Name == def.Name {
		t.Fatal("name collision")
	}
}
