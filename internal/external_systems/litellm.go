package externalsystems

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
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

func NewLiteLLM(baseURL, model, apiKey string) Client {
	return &LiteLLM{
		baseURL: strings.TrimRight(baseURL, "/"),
		model:   model,
		apiKey:  apiKey,
		client:  &http.Client{Timeout: 2 * time.Minute},
	}
}

func (l *LiteLLM) request(ctx context.Context, request domain.CompletionRequest, stream bool) (*http.Response, error) {
	model := request.Model
	if model == "" {
		model = l.model
	}
	payload := chatRequest{Model: model, Stream: stream, ReasoningEffort: request.ReasoningEffort, MaxTokens: request.MaxTokens}
	for _, message := range request.Messages {
		payload.Messages = append(payload.Messages, encodeMessage(message))
	}
	for _, tool := range request.Tools {
		payload.Tools = append(payload.Tools, encodeTool(tool))
	}
	if stream {
		payload.StreamOptions = map[string]bool{"include_usage": true}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode LiteLLM request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.baseURL+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+l.apiKey)

	resp, err := l.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("LiteLLM: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("LiteLLM: %s: %s", resp.Status, data)
	}
	return resp, nil
}

func (l *LiteLLM) Complete(ctx context.Context, request domain.CompletionRequest) (domain.CompletionResponse, error) {
	resp, err := l.request(ctx, request, false)
	if err != nil {
		return domain.CompletionResponse{}, err
	}
	defer resp.Body.Close()
	var result chatResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return domain.CompletionResponse{}, fmt.Errorf("decode LiteLLM response: %w", err)
	}
	if len(result.Choices) == 0 {
		return domain.CompletionResponse{}, fmt.Errorf("LiteLLM returned no choices")
	}
	choice := result.Choices[0]
	message := decodeMessage(choice.Message)
	message.Model = l.responseModel(resp, result.Model, request.Model)
	return domain.CompletionResponse{
		ID: result.ID, Model: result.Model, Message: message,
		FinishReason: choice.FinishReason, Usage: result.Usage.domainUsage(), CostUSD: responseCost(resp),
	}, nil
}

func (l *LiteLLM) Stream(ctx context.Context, request domain.CompletionRequest, emit func(domain.StreamChunk)) (domain.CompletionResponse, error) {
	resp, err := l.request(ctx, request, true)
	if err != nil {
		return domain.CompletionResponse{}, err
	}
	defer resp.Body.Close()

	result := domain.CompletionResponse{Message: domain.Message{Role: domain.RoleAssistant}}
	var content, reasoning strings.Builder
	calls := make(map[int]domain.ToolCall)
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		line, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		line = strings.TrimSpace(line)
		if line == "[DONE]" {
			result.Message.Content = content.String()
			result.Message.ReasoningContent = reasoning.String()
			result.Message.Model = l.responseModel(resp, result.Model, request.Model)
			indexes := make([]int, 0, len(calls))
			for index := range calls {
				indexes = append(indexes, index)
			}
			sort.Ints(indexes)
			for _, index := range indexes {
				result.Message.ToolCalls = append(result.Message.ToolCalls, calls[index])
			}
			result.CostUSD = responseCost(resp)
			return result, nil
		}
		var chunk chatResponse
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			return domain.CompletionResponse{}, fmt.Errorf("decode LiteLLM stream: %w", err)
		}
		if chunk.Error != nil {
			return domain.CompletionResponse{}, fmt.Errorf("LiteLLM stream: %s", chunk.Error.Message)
		}
		if chunk.ID != "" {
			result.ID = chunk.ID
		}
		if chunk.Model != "" {
			result.Model = chunk.Model
		}
		if chunk.Usage != nil {
			result.Usage = chunk.Usage.domainUsage()
		}
		for _, choice := range chunk.Choices {
			if choice.Index != 0 {
				continue
			}
			if choice.FinishReason != "" {
				result.FinishReason = choice.FinishReason
			}
			delta := choice.Delta
			reasoning.WriteString(delta.ReasoningContent)
			if text := delta.Content; text != "" {
				content.WriteString(text)
				if emit != nil {
					emit(domain.StreamChunk{Model: l.responseModel(resp, result.Model, request.Model), Text: text})
				}
			}
			for _, fragment := range delta.ToolCalls {
				call := calls[fragment.Index]
				if fragment.ID != "" {
					call.ID = fragment.ID
				}
				call.Name += fragment.Function.Name
				call.Arguments += fragment.Function.Arguments
				calls[fragment.Index] = call
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return domain.CompletionResponse{}, fmt.Errorf("read LiteLLM stream: %w", err)
	}
	return domain.CompletionResponse{}, io.ErrUnexpectedEOF
}

func (l *LiteLLM) responseModel(resp *http.Response, reported, selected string) string {
	if name := resp.Header.Get("x-litellm-model-name"); name != "" {
		return name
	}
	if reported != "" {
		return reported
	}
	if selected != "" {
		return selected
	}
	return l.model
}

func responseCost(resp *http.Response) *float64 {
	value := resp.Header.Get("x-litellm-response-cost")
	if trailer := resp.Trailer.Get("x-litellm-response-cost"); trailer != "" {
		value = trailer
	}
	cost, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}
	return &cost
}

// Embed sends embedding requests through the configured LiteLLM gateway.
func (l *LiteLLM) Embed(ctx context.Context, model, input string) ([]float64, error) {
	body, err := json.Marshal(map[string]string{"model": model, "input": input})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.baseURL+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+l.apiKey)
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("LiteLLM embeddings: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("LiteLLM embeddings: %s: %s", resp.Status, b)
	}
	var result struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	if len(result.Data) != 1 || len(result.Data[0].Embedding) == 0 {
		return nil, fmt.Errorf("LiteLLM returned no embedding")
	}
	return result.Data[0].Embedding, nil
}
