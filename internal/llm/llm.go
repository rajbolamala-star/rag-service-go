package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// LLM generates a completion from a prompt.
type LLM interface {
	Complete(ctx context.Context, system, user string) (string, error)
	Name() string
}

// --- OpenAI implementation ---

type OpenAILLM struct {
	apiKey string
	model  string
	client *http.Client
}

func NewOpenAI(apiKey, model string) *OpenAILLM {
	if model == "" {
		model = "gpt-4o-mini"
	}
	return &OpenAILLM{
		apiKey: apiKey,
		model:  model,
		client: &http.Client{Timeout: 60 * time.Second},
	}
}

func (l *OpenAILLM) Name() string { return "openai:" + l.model }

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (l *OpenAILLM) Complete(ctx context.Context, system, user string) (string, error) {
	reqBody := chatRequest{
		Model:       l.model,
		Temperature: 0.2, // low temp — we want grounded, factual answers
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.openai.com/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+l.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := l.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("decode chat response: %w", err)
	}
	if out.Error != nil {
		return "", fmt.Errorf("openai chat error: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("no choices returned")
	}
	return out.Choices[0].Message.Content, nil
}

// --- Mock implementation ---

// MockLLM returns a deterministic answer built from the provided context.
// Lets the pipeline run end-to-end in tests/CI with no API key.
type MockLLM struct{}

func NewMock() *MockLLM { return &MockLLM{} }

func (m *MockLLM) Name() string { return "mock" }

func (m *MockLLM) Complete(_ context.Context, _ string, user string) (string, error) {
	// Extract the question line for a believable echo answer.
	question := "your question"
	for _, line := range strings.Split(user, "\n") {
		if strings.HasPrefix(line, "Question:") {
			question = strings.TrimSpace(strings.TrimPrefix(line, "Question:"))
		}
	}
	return fmt.Sprintf(
		"[mock answer] Based on the retrieved context, here is a grounded response to: %q. "+
			"Configure OPENAI_API_KEY to enable real generation.", question), nil
}
