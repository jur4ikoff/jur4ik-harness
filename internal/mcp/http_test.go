package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPClientSessionAndSSE(t *testing.T) {
	deleted := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			if r.Header.Get("Mcp-Session-Id") != "session" {
				t.Error("missing session on delete")
			}
			deleted = true
			w.WriteHeader(204)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Method != "initialize" && (r.Header.Get("Mcp-Session-Id") != "session" || r.Header.Get("MCP-Protocol-Version") != ProtocolVersion) {
			t.Error("missing session or version")
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(202)
			return
		}
		var result string
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "session")
			result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`
		case "tools/list":
			result = `{"tools":[{"name":"echo","inputSchema":{"type":"object"}}]}`
		case "tools/call":
			result = `{"content":[{"type":"text","text":"ok"}]}`
		default:
			t.Errorf("unexpected method %s", req.Method)
			return
		}
		if req.Method == "tools/list" {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}\n\n", req.ID, result)
		} else {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, "{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":%s}", req.ID, result)
		}
	}))
	defer server.Close()
	c, err := NewHTTPClient(server.URL, nil)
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
	result, err := c.CallTool(ctx, "echo", json.RawMessage(`{}`))
	if err != nil || len(result.Content) != 1 {
		t.Fatalf("call: %+v %v", result, err)
	}
	if err = c.Close(); err != nil || !deleted {
		t.Fatalf("close: %v deleted=%v", err, deleted)
	}
}

func TestHTTPClientRenewsExpiredSession(t *testing.T) {
	inits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Method == "initialize" {
			inits++
			w.Header().Set("Mcp-Session-Id", fmt.Sprintf("session-%d", inits))
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`, req.ID)
			return
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(202)
			return
		}
		if r.Header.Get("Mcp-Session-Id") == "session-1" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[]}}`, req.ID)
	}))
	defer server.Close()
	c, err := NewHTTPClient(server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err = c.ListTools(context.Background()); err != nil || inits != 2 {
		t.Fatalf("renewal: %v, initializations %d", err, inits)
	}
}
