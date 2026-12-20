package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

const ProtocolVersion = "2025-06-18"

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}
type CallResult struct {
	Content           []json.RawMessage `json:"content"`
	StructuredContent json.RawMessage   `json:"structuredContent,omitempty"`
	IsError           bool              `json:"isError"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("MCP error %d: %s", e.Code, e.Message) }

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}
type outcome struct {
	result json.RawMessage
	err    error
}

type Client struct {
	process        *Process
	http           *httpTransport
	writeMu        sync.Mutex
	mu             sync.Mutex
	next           int64
	pending        map[string]chan outcome
	closed         chan struct{}
	readErr        error
	toolsSupported atomic.Bool
}

func NewClient(p *Process) *Client {
	c := &Client{process: p, pending: make(map[string]chan outcome), closed: make(chan struct{})}
	go c.readLoop()
	return c
}
func (c *Client) send(message any) error {
	b, err := json.Marshal(message)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.process.Stdin.Write(append(b, '\n'))
	return err
}
func (c *Client) readLoop() {
	scanner := bufio.NewScanner(c.process.Stdout)
	scanner.Buffer(make([]byte, 4096), 16<<20)
	var readErr error
	for scanner.Scan() {
		var msg response
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil || msg.JSONRPC != "2.0" {
			readErr = errors.New("invalid MCP JSON-RPC message")
			break
		}
		if msg.Method != "" {
			if len(msg.ID) > 0 {
				_ = c.send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "error": map[string]any{"code": -32601, "message": "Method not supported"}})
			}
			continue
		}
		c.mu.Lock()
		ch := c.pending[string(msg.ID)]
		if ch != nil {
			delete(c.pending, string(msg.ID))
		}
		c.mu.Unlock()
		if ch != nil {
			var err error
			if msg.Error != nil {
				err = msg.Error
			}
			ch <- outcome{msg.Result, err}
		}
	}
	if readErr == nil {
		readErr = scanner.Err()
	}
	if readErr == nil {
		readErr = io.EOF
	}
	c.mu.Lock()
	c.readErr = readErr
	close(c.closed)
	c.mu.Unlock()
}
func (c *Client) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if c.http != nil {
		c.http.mu.RLock()
		previousSession := c.http.session
		c.http.mu.RUnlock()
		result, err := c.http.request(ctx, method, params)
		if !errors.Is(err, errSessionExpired) || method == "initialize" {
			return result, err
		}
		c.http.recovery.Lock()
		defer c.http.recovery.Unlock()
		c.http.mu.RLock()
		currentSession := c.http.session
		c.http.mu.RUnlock()
		if currentSession == previousSession {
			if err := c.Initialize(ctx); err != nil {
				return nil, fmt.Errorf("reinitialize MCP session: %w", err)
			}
		}
		return c.http.request(ctx, method, params)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	select {
	case <-c.closed:
		err := c.readErr
		c.mu.Unlock()
		return nil, err
	default:
	}
	c.next++
	id := c.next
	key := fmt.Sprint(id)
	ch := make(chan outcome, 1)
	c.pending[key] = ch
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.pending, key); c.mu.Unlock() }()
	if err := c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	select {
	case result := <-ch:
		return result.result, result.err
	case <-ctx.Done():
		_ = c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": map[string]any{"requestId": id, "reason": ctx.Err().Error()}})
		return nil, ctx.Err()
	case <-c.closed:
		c.mu.Lock()
		err := c.readErr
		c.mu.Unlock()
		return nil, err
	}
}
func (c *Client) Initialize(ctx context.Context) error {
	result, err := c.request(ctx, "initialize", map[string]any{"protocolVersion": ProtocolVersion, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "jur4ik-harness", "version": "1.0.0"}})
	if err != nil {
		return err
	}
	var init struct {
		ProtocolVersion string                     `json:"protocolVersion"`
		Capabilities    map[string]json.RawMessage `json:"capabilities"`
	}
	if err = json.Unmarshal(result, &init); err != nil {
		return fmt.Errorf("invalid initialize response: %w", err)
	}
	if init.ProtocolVersion != ProtocolVersion {
		return fmt.Errorf("unsupported MCP protocol version %q", init.ProtocolVersion)
	}
	_, supported := init.Capabilities["tools"]
	c.toolsSupported.Store(supported)
	if c.http != nil {
		return c.http.notify(ctx, "notifications/initialized")
	}
	return c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
}
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	if !c.toolsSupported.Load() {
		return nil, nil
	}
	var all []Tool
	cursor := ""
	seen := map[string]bool{}
	for {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := c.request(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var page struct {
			Tools []Tool `json:"tools"`
			Next  string `json:"nextCursor"`
		}
		if err = json.Unmarshal(raw, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Tools...)
		if page.Next == "" {
			return all, nil
		}
		if seen[page.Next] {
			return nil, errors.New("MCP tools/list repeated cursor")
		}
		seen[page.Next] = true
		cursor = page.Next
	}
}
func (c *Client) CallTool(ctx context.Context, name string, arguments json.RawMessage) (CallResult, error) {
	var result CallResult
	var args map[string]json.RawMessage
	if name == "" || json.Unmarshal(arguments, &args) != nil || args == nil {
		return result, errors.New("tool name and JSON object arguments are required")
	}
	raw, err := c.request(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return result, err
	}
	return result, nil
}
