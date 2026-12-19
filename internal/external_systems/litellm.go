package externalsystems

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jur4ikoff/jur4ik-harness.git/internal/domain"
)

type LiteLLM struct {
	baseURL string
	model   string
	apiKey  string
	client  *http.Client
}

func NewLiteLLM(baseURL, model, apiKey string) *LiteLLM {
	return &LiteLLM{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 2 * time.Minute},
	}
}

type chatMessage struct {
	Role    domain.Role `json:"role"`
	Content string      `json:"content"`
}

func (l *LiteLLM) Complete(ctx context.Context, history []domain.Message) (domain.Message, error) {
	messages := make([]chatMessage, 0, len(history))
	for _, entry := range history {
		messages = append(messages, chatMessage{Role: entry.Role, Content: entry.Content})
	}
	payload := struct {
		Model    string        `json:"model"`
		Messages []chatMessage `json:"messages"`
		Stream   bool          `json:"stream"`
	}{Model: l.model, Messages: messages}
	body, err := json.Marshal(payload)
	if err != nil {
		return domain.Message{}, fmt.Errorf("encode LiteLLM request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.baseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return domain.Message{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+l.apiKey)

	resp, err := l.client.Do(req)
	if err != nil {
		return domain.Message{}, fmt.Errorf("LiteLLM: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return domain.Message{}, fmt.Errorf("LiteLLM: %s: %s", resp.Status, data)
	}

	var result struct {
		Choices []struct {
			Message chatMessage `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return domain.Message{}, fmt.Errorf("decode LiteLLM response: %w", err)
	}
	if len(result.Choices) == 0 {
		return domain.Message{}, fmt.Errorf("LiteLLM returned no choices")
	}
	return domain.Message{Role: domain.RoleAssistant, Content: result.Choices[0].Message.Content}, nil
}
