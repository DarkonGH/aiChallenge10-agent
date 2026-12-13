package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// OllamaOptions controls one native Ollama /api/chat call. The native API is
// used instead of the OpenAI-compatible endpoint because only it exposes
// num_ctx and a full JSON schema through "format".
type OllamaOptions struct {
	NumCtx      int
	NumPredict  int
	Temperature float64
	Seed        int
	Think       *bool
	Format      any
}

// OllamaResponse is one non-streaming native Ollama response.
type OllamaResponse struct {
	Content            string
	DoneReason         string
	PromptEvalCount    int
	EvalCount          int
	TotalDuration      time.Duration
	LoadDuration       time.Duration
	PromptEvalDuration time.Duration
	EvalDuration       time.Duration
	TTFB               time.Duration
}

// OllamaClient is a minimal client for the native Ollama API.
type OllamaClient struct {
	baseURL string
	http    *http.Client
}

// NewOllamaClient builds a client from OLLAMA_BASE_URL, defaulting to the
// usual local daemon address.
func NewOllamaClient() *OllamaClient {
	base := strings.TrimSpace(os.Getenv("OLLAMA_BASE_URL"))
	if base == "" {
		base = "http://127.0.0.1:11434"
	}
	return NewOllamaClientAt(base)
}

// NewOllamaClientAt builds a client for an explicit endpoint.
func NewOllamaClientAt(baseURL string) *OllamaClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	baseURL = strings.TrimSuffix(baseURL, "/v1")
	return &OllamaClient{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 300 * time.Second},
	}
}

// Configured reports whether a base URL is present.
func (c *OllamaClient) Configured() bool {
	return c != nil && strings.TrimSpace(c.baseURL) != ""
}

// CheckModel verifies that the model is installed locally. It returns the
// available names so a typo is easy to fix without another command.
func (c *OllamaClient) CheckModel(ctx context.Context, model string) error {
	if !c.Configured() {
		return fmt.Errorf("ollama: base URL не задан")
	}
	if strings.TrimSpace(model) == "" {
		return fmt.Errorf("ollama: модель не задана")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/tags", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var tags struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &tags); err != nil {
		return fmt.Errorf("ollama: разбор /api/tags: %w", err)
	}
	want := strings.TrimSpace(model)
	var available []string
	for _, m := range tags.Models {
		name := m.Name
		if name == "" {
			name = m.Model
		}
		available = append(available, name)
		if name == want || strings.TrimSuffix(name, ":latest") == strings.TrimSuffix(want, ":latest") {
			return nil
		}
	}
	return fmt.Errorf("ollama: модель %q не установлена; доступны: %s", model, strings.Join(available, ", "))
}

// Chat calls /api/chat without streaming. It is enough for the Day28
// structured-answer experiment: streamed JSON would only make validation
// harder, while native metrics are still available.
func (c *OllamaClient) Chat(ctx context.Context, model string, messages []Message, opts OllamaOptions) (*OllamaResponse, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("ollama: base URL не задан")
	}
	if strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("ollama: модель не задана")
	}

	wire := make([]ollamaMessage, 0, len(messages))
	for _, m := range messages {
		wire = append(wire, ollamaMessage{Role: m.Role, Content: m.Content})
	}
	reqBody := ollamaChatRequest{
		Model:    model,
		Messages: wire,
		Stream:   false,
		Format:   opts.Format,
		Think:    opts.Think,
		Options: ollamaRequestOptions{
			NumCtx:      opts.NumCtx,
			NumPredict:  opts.NumPredict,
			Temperature: opts.Temperature,
			Seed:        opts.Seed,
		},
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed ollamaChatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("ollama: разбор ответа: %w", err)
	}
	return &OllamaResponse{
		Content:            parsed.Message.Content,
		DoneReason:         parsed.DoneReason,
		PromptEvalCount:    parsed.PromptEvalCount,
		EvalCount:          parsed.EvalCount,
		TotalDuration:      time.Duration(parsed.TotalDuration),
		LoadDuration:       time.Duration(parsed.LoadDuration),
		PromptEvalDuration: time.Duration(parsed.PromptEvalDuration),
		EvalDuration:       time.Duration(parsed.EvalDuration),
	}, nil
}

// ChatStream calls /api/chat with streaming enabled and records time to the
// first non-empty content token. It is used by the Day29 matrix so TTFB and
// full latency are measured on the same request.
func (c *OllamaClient) ChatStream(ctx context.Context, model string, messages []Message, opts OllamaOptions, onToken func(string)) (*OllamaResponse, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("ollama: base URL не задан")
	}
	if strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("ollama: модель не задана")
	}
	wire := make([]ollamaMessage, 0, len(messages))
	for _, m := range messages {
		wire = append(wire, ollamaMessage{Role: m.Role, Content: m.Content})
	}
	reqBody := ollamaChatRequest{
		Model:    model,
		Messages: wire,
		Stream:   true,
		Format:   opts.Format,
		Think:    opts.Think,
		Options: ollamaRequestOptions{
			NumCtx:      opts.NumCtx,
			NumPredict:  opts.NumPredict,
			Temperature: opts.Temperature,
			Seed:        opts.Seed,
		},
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out OllamaResponse
	var content strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 2<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var chunk ollamaChatResponse
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			return nil, fmt.Errorf("ollama: разбор stream: %w", err)
		}
		if chunk.Message.Content != "" {
			if out.TTFB == 0 {
				out.TTFB = time.Since(start)
			}
			content.WriteString(chunk.Message.Content)
			if onToken != nil {
				onToken(chunk.Message.Content)
			}
		}
		if chunk.Done {
			out.DoneReason = chunk.DoneReason
			out.PromptEvalCount = chunk.PromptEvalCount
			out.EvalCount = chunk.EvalCount
			out.TotalDuration = time.Duration(chunk.TotalDuration)
			out.LoadDuration = time.Duration(chunk.LoadDuration)
			out.PromptEvalDuration = time.Duration(chunk.PromptEvalDuration)
			out.EvalDuration = time.Duration(chunk.EvalDuration)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("ollama: чтение stream: %w", err)
	}
	out.Content = content.String()
	if out.TTFB == 0 {
		out.TTFB = time.Since(start)
	}
	return &out, nil
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ollamaRequestOptions struct {
	NumCtx     int `json:"num_ctx,omitempty"`
	NumPredict int `json:"num_predict,omitempty"`
	// Temperature is deliberately not omitempty: 0 is the value that makes
	// structured evaluation reproducible, and omitting it would let Ollama
	// fall back to its non-zero default.
	Temperature float64 `json:"temperature"`
	Seed        int     `json:"seed,omitempty"`
}

type ollamaChatRequest struct {
	Model    string               `json:"model"`
	Messages []ollamaMessage      `json:"messages"`
	Stream   bool                 `json:"stream"`
	Format   any                  `json:"format,omitempty"`
	Think    *bool                `json:"think,omitempty"`
	Options  ollamaRequestOptions `json:"options,omitempty"`
}

type ollamaChatResponse struct {
	Model   string `json:"model"`
	Message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message"`
	Done               bool   `json:"done"`
	DoneReason         string `json:"done_reason"`
	TotalDuration      int64  `json:"total_duration"`
	LoadDuration       int64  `json:"load_duration"`
	PromptEvalCount    int    `json:"prompt_eval_count"`
	PromptEvalDuration int64  `json:"prompt_eval_duration"`
	EvalCount          int    `json:"eval_count"`
	EvalDuration       int64  `json:"eval_duration"`
}
