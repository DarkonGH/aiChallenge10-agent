package hybrid

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/config"
	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

const defaultSystem = "Ты — полезный ассистент. Отвечай на русском языке, точно и по делу. Не выдумывай факты."

// Generator is one model endpoint: local Ollama or a cloud OpenAI-compatible
// chat. Tests replace it with a stub.
type Generator interface {
	Generate(ctx context.Context, prompt string) (Attempt, error)
	Name() string
}

// OllamaGenerator calls the native Ollama API with a fixed context and seed.
// It streams internally to measure time to first token, but returns only the
// complete answer.
type OllamaGenerator struct {
	Client      *llm.OllamaClient
	Model       string
	NumCtx      int
	NumPredict  int
	Temperature float64
	Seed        int
	Think       *bool
	Label       string
	System      string
}

func (g *OllamaGenerator) Name() string {
	if g.Label != "" {
		return g.Label
	}
	return "local"
}

func (g *OllamaGenerator) Generate(ctx context.Context, prompt string) (Attempt, error) {
	start := time.Now()
	system := g.System
	if system == "" {
		system = defaultSystem
	}
	resp, err := g.Client.ChatStream(ctx, g.Model, []llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: prompt},
	}, llm.OllamaOptions{
		NumCtx:      g.NumCtx,
		NumPredict:  g.NumPredict,
		Temperature: g.Temperature,
		Seed:        g.Seed,
		Think:       g.Think,
	}, nil)
	attempt := Attempt{
		Source: g.Name(),
		Model:  g.Model,
	}
	if err != nil {
		attempt.ElapsedMS = time.Since(start).Milliseconds()
		attempt.Error = err.Error()
		return attempt, err
	}
	attempt.Answer = strings.TrimSpace(resp.Content)
	attempt.PromptTokens = resp.PromptEvalCount
	attempt.CompletionTokens = resp.EvalCount
	attempt.ElapsedMS = time.Since(start).Milliseconds()
	attempt.TTFBMS = resp.TTFB.Milliseconds()
	if resp.EvalDuration > 0 && resp.EvalCount > 0 {
		attempt.TokPerSec = float64(resp.EvalCount) / resp.EvalDuration.Seconds()
	} else if attempt.ElapsedMS > 0 && resp.EvalCount > 0 {
		attempt.TokPerSec = float64(resp.EvalCount) / (float64(attempt.ElapsedMS) / 1000)
	}
	if attempt.Answer == "" {
		attempt.Error = "пустой ответ"
		return attempt, fmt.Errorf("пустой ответ")
	}
	return attempt, nil
}

// CloudGenerator calls an OpenAI-compatible endpoint. The cost is accumulated
// per attempt from the actual usage and the model's published rates.
type CloudGenerator struct {
	Client      *llm.ChatClient
	Model       string
	MaxTokens   int
	Temperature float64
	System      string
}

func (g *CloudGenerator) Name() string { return "cloud" }

func (g *CloudGenerator) Generate(ctx context.Context, prompt string) (Attempt, error) {
	start := time.Now()
	system := g.System
	if system == "" {
		system = defaultSystem
	}
	resp, err := g.Client.Chat(ctx, g.Model, []llm.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: prompt},
	}, nil, g.Temperature)
	attempt := Attempt{
		Source: "cloud",
		Model:  g.Model,
	}
	if err != nil {
		attempt.ElapsedMS = time.Since(start).Milliseconds()
		attempt.Error = err.Error()
		return attempt, err
	}
	attempt.Answer = strings.TrimSpace(resp.Content)
	attempt.PromptTokens = resp.Usage.PromptTokens
	attempt.CompletionTokens = resp.Usage.CompletionTokens
	attempt.ElapsedMS = time.Since(start).Milliseconds()
	if attempt.ElapsedMS > 0 && attempt.CompletionTokens > 0 {
		attempt.TokPerSec = float64(attempt.CompletionTokens) / (float64(attempt.ElapsedMS) / 1000)
	}
	if m, ok := config.FindModel(g.Model); ok {
		attempt.CostUSD = m.CostUsd(resp.Usage.PromptTokens, resp.Usage.PromptTokensDetails.CachedTokens, resp.Usage.CompletionTokens)
	}
	if attempt.Answer == "" {
		attempt.Error = "пустой ответ"
		return attempt, fmt.Errorf("пустой ответ")
	}
	return attempt, nil
}
