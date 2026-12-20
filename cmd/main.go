package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strconv"

	"github.com/joho/godotenv"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/agent"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/cli"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/external_systems"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/tools"
)

func main() {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Fatal(err)
	}
	apiKey := envOr("LITELLM_API_KEY", os.Getenv("LITELLM_MASTER_KEY"))
	if apiKey == "" {
		log.Fatal("LITELLM_API_KEY or LITELLM_MASTER_KEY is required in .env or environment")
	}
	modelName := envOr("LITELLM_MODEL", "qwen-local")
	client := externalsystems.NewLiteLLM(
		envOr("LITELLM_BASE_URL", "http://127.0.0.1:4000"),
		modelName,
		apiKey,
	)
	effort, err := domain.ParseReasoningEffort(envOr("LITELLM_REASONING_EFFORT", "none"))
	if err != nil {
		log.Fatal(err)
	}
	registry := tools.NewRegistry()
	if err := registry.Register(tools.CurrentTime{}); err != nil {
		log.Fatal(err)
	}
	for _, name := range []string{"read_file", "write_file", "edit_file", "list_directory", "shell"} {
		if err := registry.Register(tools.WorkspaceTool{Name: name, Dir: "."}); err != nil {
			log.Fatal(err)
		}
	}
	skillsRoot := envOr("AGENT_SKILLS_DIR", filepath.Join(envOr("AGENT_WORKSPACE_ROOT", "."), ".agents", "skills"))
	if err := registry.Register(tools.LoadSkill{Root: skillsRoot}); err != nil {
		log.Fatal(err)
	}
	maxIterations, err := strconv.Atoi(envOr("AGENT_MAX_ITERATIONS", strconv.Itoa(agent.DefaultMaxIterations)))
	if err != nil || maxIterations <= 0 {
		log.Fatal("AGENT_MAX_ITERATIONS must be a positive integer")
	}
	chat := controller.NewChat(client, effort, registry, maxIterations)
	chat.SetWorkspace(envOr("AGENT_WORKSPACE_ROOT", "."), ".")
	chat.SetSkillsRoot(skillsRoot)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := cli.Run(ctx, chat, modelName); err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
