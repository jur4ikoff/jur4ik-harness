package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/joho/godotenv"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/cli"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/contextwindow"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/external_systems"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/mcp"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/storage"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		return err
	}
	apiKey := envOr("LITELLM_API_KEY", os.Getenv("LITELLM_MASTER_KEY"))
	if apiKey == "" {
		return fmt.Errorf("LITELLM_API_KEY or LITELLM_MASTER_KEY is required in .env or environment")
	}
	modelName := envOr("LITELLM_MODEL", "qwen-local")
	client := externalsystems.NewLiteLLM(
		envOr("LITELLM_BASE_URL", "http://127.0.0.1:4000"),
		modelName,
		apiKey,
	)
	effort, err := domain.ParseReasoningEffort(envOr("LITELLM_REASONING_EFFORT", "none"))
	if err != nil {
		return err
	}
	store, err := storage.Open(envOr("AGENT_DB_PATH", "harness.db"))
	if err != nil {
		return err
	}
	defer store.Close()
	session := envOr("AGENT_SESSION_ID", "default")
	// Create the session before memory tools can save facts.
	if _, err = store.Load(context.Background(), session); err != nil {
		return err
	}
	registry := tools.NewRegistry()
	if err := registry.Register(tools.CurrentTime{}); err != nil {
		return err
	}
	for _, name := range []string{"read_file", "write_file", "edit_file", "list_directory", "shell"} {
		if err := registry.Register(tools.WorkspaceTool{Name: name, Dir: "."}); err != nil {
			return err
		}
	}
	skillsRoot := envOr("AGENT_SKILLS_DIR", filepath.Join(envOr("AGENT_WORKSPACE_ROOT", "."), ".agents", "skills"))
	if err := registry.Register(tools.LoadSkill{Root: skillsRoot}); err != nil {
		return err
	}
	if model := os.Getenv("LITELLM_EMBEDDING_MODEL"); model != "" {
		if err := registry.Register(tools.SaveMemory{Store: store, Embedder: client, Session: session, Model: model}); err != nil {
			return err
		}
	}
	maxIterations, err := strconv.Atoi(envOr("AGENT_MAX_ITERATIONS", strconv.Itoa(agent.DefaultMaxIterations)))
	if err != nil || maxIterations <= 0 {
		return fmt.Errorf("AGENT_MAX_ITERATIONS must be a positive integer")
	}
	models, err := externalsystems.ConfiguredModels(envOr("LITELLM_CONFIG_PATH", "./chart/litellm/config.yaml"))
	if err != nil {
		return err
	}
	chat := controller.NewChat(client, effort, registry, maxIterations)
	chat.SetModels(modelName, models)
	chat.SetWorkspace(envOr("AGENT_WORKSPACE_ROOT", "."), ".")
	chat.SetSkillsRoot(skillsRoot)
	if err := chat.SetPersistence(context.Background(), store, session); err != nil {
		return err
	}
	window, err := strconv.Atoi(envOr("AGENT_CONTEXT_WINDOW", "8192"))
	if err != nil || window <= 0 {
		return fmt.Errorf("AGENT_CONTEXT_WINDOW must be a positive integer")
	}
	reserve, err := strconv.Atoi(envOr("AGENT_RESPONSE_RESERVE", "1024"))
	if err != nil || reserve <= 0 || reserve >= window {
		return fmt.Errorf("AGENT_RESPONSE_RESERVE must be positive and smaller than AGENT_CONTEXT_WINDOW")
	}
	manager := contextwindow.Manager{Client: client, Window: window, Reserve: reserve}
	chat.SetContextManager(manager.Prepare)

	ctx, cancel := context.WithCancel(context.Background())
	path := envOr("MCP_CONFIG", "chart/mcp/config.json")
	cfg, err := mcp.ReadConfig(path)
	if err != nil {
		cancel()
		return err
	}
	timeout, err := time.ParseDuration(envOr("MCP_CONNECT_TIMEOUT", "30s"))
	if err != nil || timeout <= 0 {
		cancel()
		return fmt.Errorf("MCP_CONNECT_TIMEOUT must be a positive duration, for example 30s")
	}
	ready := make(chan struct{})
	done := make(chan struct{})
	var connectErr error
	go func() {
		defer close(done)
		manager, err := mcp.Start(ctx, cfg, os.Stderr)
		if err != nil {
			connectErr = err
			close(ready)
			return
		}
		defer manager.Close()
		var clients []*mcp.Client
		defer func() {
			for _, c := range clients {
				_ = c.Close()
			}
		}()
		connectErr = connectMCP(ctx, cfg, manager, registry, timeout, &clients)
		close(ready)
		if connectErr == nil {
			<-ctx.Done()
		}
	}()
	chat.SetReadyWaiter(func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ready:
			return connectErr
		}
	})
	err = cli.Run(ctx, chat, modelName)
	cancel()
	<-done
	return err
}

func connectMCP(ctx context.Context, cfg mcp.Config, manager *mcp.Manager, registry *tools.Registry, timeout time.Duration, clients *[]*mcp.Client) error {
	for name, server := range cfg.Servers {
		var client *mcp.Client
		if server.URL != "" {
			var err error
			client, err = mcp.NewHTTPClient(server.URL, server.Headers)
			if err != nil {
				return fmt.Errorf("MCP server %q: %w", name, err)
			}
			*clients = append(*clients, client)
		} else {
			client = mcp.NewClient(manager.Servers[name])
		}
		err := retryMCP(ctx, timeout, server.URL != "", func(callCtx context.Context) error { return client.Initialize(callCtx) })
		if err != nil {
			return fmt.Errorf("MCP server %q initialization: %w", name, err)
		}
		var discovered []mcp.Tool
		err = retryMCP(ctx, timeout, server.URL != "", func(callCtx context.Context) error {
			var err error
			discovered, err = client.ListTools(callCtx)
			return err
		})
		if err != nil {
			return fmt.Errorf("MCP server %q tool discovery: %w", name, err)
		}
		for _, tool := range discovered {
			if tool.Name == "" {
				return fmt.Errorf("MCP server %q returned a tool without a name", name)
			}
			if err := registry.Register(mcp.Adapter{Client: client, Server: name, Tool: tool}); err != nil {
				return fmt.Errorf("register MCP server %q tool %q: %w", name, tool.Name, err)
			}
		}
	}
	return nil
}

// Retry only network timeouts during initialization and discovery, never tool calls.
func retryMCP(ctx context.Context, timeout time.Duration, retry bool, op func(context.Context) error) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		callCtx, cancel := context.WithTimeout(ctx, timeout)
		err = op(callCtx)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var netErr net.Error
		if !retry || (!errors.Is(err, context.DeadlineExceeded) && !(errors.As(err, &netErr) && netErr.Timeout())) {
			return err
		}
		if attempt < 2 {
			timer := time.NewTimer(time.Duration(attempt+1) * time.Second)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					<-timer.C
				}
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return fmt.Errorf("after 3 attempts: %w", err)
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
