package main

import (
	"context"
	"log"
	"os"

	"github.com/joho/godotenv"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/cli"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/controller"
	"github.com/jur4ikoff/jur4ik-harness.git/internal/external_systems"
)

func main() {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Fatal(err)
	}
	apiKey := os.Getenv("LITELLM_MASTER_KEY")
	if apiKey == "" {
		log.Fatal("LITELLM_MASTER_KEY is required in .env or environment")
	}
	client := externalsystems.NewLiteLLM(
		envOr("LITELLM_BASE_URL", "http://127.0.0.1:4000"),
		envOr("LITELLM_MODEL", "qwen-local"),
		apiKey,
	)
	chat := controller.NewChat(client)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := cli.Run(ctx, chat); err != nil {
		log.Fatal(err)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
