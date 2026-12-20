package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var errSessionExpired = errors.New("MCP HTTP session expired")

type httpTransport struct {
	url      string
	headers  map[string]string
	client   *http.Client
	mu       sync.RWMutex
	session  string
	next     atomic.Int64
	recovery sync.Mutex
}

func NewHTTPClient(endpoint string, headers map[string]string) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, fmt.Errorf("invalid MCP HTTP URL")
	}
	h := make(map[string]string, len(headers))
	for k, v := range headers {
		switch strings.ToLower(k) {
		case "content-type", "accept", "mcp-session-id", "mcp-protocol-version":
			return nil, fmt.Errorf("reserved HTTP header %q", k)
		}
		h[k] = v
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSHandshakeTimeout = 30 * time.Second
	return &Client{http: &httpTransport{url: endpoint, headers: h, client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}}, nil
}
func (h *httpTransport) do(ctx context.Context, method string, body []byte, initial bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, h.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if !initial {
		req.Header.Set("MCP-Protocol-Version", ProtocolVersion)
		h.mu.RLock()
		session := h.session
		h.mu.RUnlock()
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
	}
	res, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		if res.StatusCode == http.StatusNotFound && !initial && req.Header.Get("Mcp-Session-Id") != "" {
			return nil, errSessionExpired
		}
		return nil, fmt.Errorf("MCP HTTP status %d", res.StatusCode)
	}
	if initial {
		h.mu.Lock()
		h.session = res.Header.Get("Mcp-Session-Id")
		h.mu.Unlock()
	}
	return res, nil
}
func (h *httpTransport) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := h.next.Add(1)
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	res, err := h.do(ctx, http.MethodPost, b, method == "initialize")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	var msg response
	switch typ {
	case "application/json":
		err = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&msg)
	case "text/event-stream":
		scanner := bufio.NewScanner(res.Body)
		scanner.Buffer(make([]byte, 4096), 16<<20)
		var data []string
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if len(data) > 0 {
					var candidate response
					if err = json.Unmarshal([]byte(strings.Join(data, "\n")), &candidate); err != nil {
						return nil, err
					}
					if candidate.Method == "" && string(candidate.ID) == fmt.Sprint(id) {
						msg = candidate
						found = true
						break
					}
					if candidate.Method != "" && len(candidate.ID) > 0 {
						return nil, errors.New("MCP server requests in SSE are not supported")
					}
					data = nil
				}
				continue
			}
			if strings.HasPrefix(line, "data:") {
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
		}
		if !found {
			if scanner.Err() != nil {
				return nil, scanner.Err()
			}
			return nil, errors.New("MCP SSE stream ended without response")
		}
	default:
		return nil, fmt.Errorf("unsupported MCP content type %q", typ)
	}
	if err != nil {
		return nil, err
	}
	if msg.JSONRPC != "2.0" || string(msg.ID) != fmt.Sprint(id) {
		return nil, errors.New("invalid MCP response ID or version")
	}
	if msg.Error != nil {
		return nil, msg.Error
	}
	return msg.Result, nil
}
func (h *httpTransport) notify(ctx context.Context, method string) error {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method})
	res, err := h.do(ctx, http.MethodPost, b, false)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}
func (c *Client) Close() error {
	if c.http == nil {
		return nil
	}
	c.http.mu.RLock()
	session := c.http.session
	c.http.mu.RUnlock()
	if session == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := c.http.do(ctx, http.MethodDelete, nil, false)
	if err != nil {
		return err
	}
	return res.Body.Close()
}
