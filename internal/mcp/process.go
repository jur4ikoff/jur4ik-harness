// Package mcp manages stdio MCP server processes.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type ServerConfig struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	Dir     string            `json:"dir"`
}
type Config struct {
	Servers map[string]ServerConfig `json:"servers"`
}

var envReference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func ReadConfig(path string) (Config, error) {
	var cfg Config
	b, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	if err = json.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("invalid MCP config: %w", err)
	}
	for name, server := range cfg.Servers {
		var missingURL string
		server.URL = envReference.ReplaceAllStringFunc(server.URL, func(reference string) string {
			variable := reference[2 : len(reference)-1]
			result, ok := os.LookupEnv(variable)
			if !ok || result == "" {
				missingURL = variable
			}
			return result
		})
		if missingURL != "" {
			return cfg, fmt.Errorf("MCP server %q URL requires environment variable %s", name, missingURL)
		}
		for key, value := range server.Headers {
			var missing string
			expanded := envReference.ReplaceAllStringFunc(value, func(reference string) string {
				variable := reference[2 : len(reference)-1]
				result, ok := os.LookupEnv(variable)
				if !ok || result == "" {
					missing = variable
				}
				return result
			})
			if missing != "" {
				return cfg, fmt.Errorf("MCP server %q header %q requires environment variable %s", name, key, missing)
			}
			server.Headers[key] = expanded
		}
		cfg.Servers[name] = server
		if strings.TrimSpace(name) == "" || (strings.TrimSpace(server.Command) == "") == (strings.TrimSpace(server.URL) == "") {
			return cfg, fmt.Errorf("MCP server name is required and exactly one of command or url must be set")
		}
	}
	return cfg, nil
}

type Process struct {
	Stdin     io.WriteCloser
	Stdout    io.ReadCloser
	cmd       *exec.Cmd
	done      chan struct{}
	mu        sync.Mutex
	waitErr   error
	closeOnce sync.Once
}

func start(ctx context.Context, cfg ServerConfig, stderr io.Writer) (*Process, error) {
	cmd := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
	cmd.Dir = cfg.Dir
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	for k, v := range cfg.Env {
		if strings.ContainsAny(k, "=\x00") || k == "" || strings.ContainsRune(v, 0) {
			return nil, fmt.Errorf("invalid environment variable %q", k)
		}
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	p := &Process{Stdin: in, Stdout: out, cmd: cmd, done: make(chan struct{})}
	go func() { err := cmd.Wait(); p.mu.Lock(); p.waitErr = err; p.mu.Unlock(); close(p.done) }()
	return p, nil
}
func (p *Process) Done() <-chan struct{} { return p.done }
func (p *Process) Err() error {
	select {
	case <-p.done:
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.waitErr
	default:
		return nil
	}
}

// Close closes stdin and waits briefly before terminating an unresponsive process.
func (p *Process) Close() error {
	p.closeOnce.Do(func() {
		p.Stdin.Close()
		select {
		case <-p.done:
		case <-time.After(time.Second):
			_ = p.cmd.Process.Kill()
			<-p.done
		}
		p.Stdout.Close()
	})
	return nil
}

type Manager struct{ Servers map[string]*Process }

func Start(ctx context.Context, cfg Config, stderr io.Writer) (*Manager, error) {
	m := &Manager{Servers: make(map[string]*Process)}
	names := make([]string, 0, len(cfg.Servers))
	for name := range cfg.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if strings.TrimSpace(name) == "" || (strings.TrimSpace(cfg.Servers[name].Command) == "") == (strings.TrimSpace(cfg.Servers[name].URL) == "") {
			m.Close()
			return nil, fmt.Errorf("MCP server name is required and exactly one of command or url must be set")
		}
		if cfg.Servers[name].URL != "" {
			continue
		}
		p, err := start(ctx, cfg.Servers[name], stderr)
		if err != nil {
			m.Close()
			return nil, fmt.Errorf("start MCP server %q: %w", name, err)
		}
		m.Servers[name] = p
	}
	return m, nil
}
func (m *Manager) Close() {
	for _, p := range m.Servers {
		_ = p.Close()
	}
}
