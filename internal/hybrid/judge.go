package hybrid

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

// Judge reviews a local answer. It is deliberately a local model: a cloud
// judge would leak the very content the local-first policy is protecting.
type Judge interface {
	Review(ctx context.Context, req Request, answer string) (JudgeResult, time.Duration, error)
}

// OllamaJudge is a local LLM-as-judge with a strict JSON verdict.
type OllamaJudge struct {
	Client     *llm.OllamaClient
	Model      string
	NumCtx     int
	NumPredict int
	Timeout    time.Duration
}

var judgeSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"verdict": map[string]any{"type": "string", "enum": []string{"pass", "fail"}},
		"score":   map[string]any{"type": "number"},
		"reasons": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required":             []string{"verdict", "score", "reasons"},
	"additionalProperties": false,
}

const judgeSystem = `Ты — строгий приёмщик ответов. Проверь, полностью ли ответ решает задачу пользователя.
Оценивай только по тексту задачи и критериям. Не придумывай факты.
Ответ считается pass, только если он верен, полон и не содержит выдумок.
Если ответа недостаточно, верни fail.
Верни строго JSON: {"verdict":"pass"|"fail","score":0..1,"reasons":["..."]}.`

// Review asks the local judge for a verdict. A judge failure is returned as an
// error; the caller treats it as a failed check (fail closed).
func (j *OllamaJudge) Review(ctx context.Context, req Request, answer string) (JudgeResult, time.Duration, error) {
	start := time.Now()
	if j == nil || j.Client == nil || !j.Client.Configured() {
		return JudgeResult{}, 0, fmt.Errorf("судья не настроен")
	}
	timeout := j.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	task := strings.TrimSpace(req.Question)
	if task == "" {
		task = strings.TrimSpace(req.Prompt)
	}
	rubric := strings.TrimSpace(req.Rubric)
	if rubric == "" {
		rubric = "Ответ должен быть фактически верным, полным и без выдумок."
	}
	prompt := "ЗАДАЧА:\n" + task + "\n\nКРИТЕРИИ:\n" + rubric + "\n\nОТВЕТ:\n" + strings.TrimSpace(answer)
	resp, err := j.Client.Chat(cctx, j.Model, []llm.Message{
		{Role: "system", Content: judgeSystem},
		{Role: "user", Content: prompt},
	}, llm.OllamaOptions{
		NumCtx:      j.NumCtx,
		NumPredict:  j.NumPredict,
		Temperature: 0,
		Seed:        42,
		Format:      judgeSchema,
	})
	if err != nil {
		return JudgeResult{}, time.Since(start), fmt.Errorf("судья: %w", err)
	}
	result, err := parseJudge(resp.Content)
	if err != nil {
		return JudgeResult{}, time.Since(start), err
	}
	return result, time.Since(start), nil
}

func parseJudge(raw string) (JudgeResult, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)
	var r JudgeResult
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return JudgeResult{}, fmt.Errorf("судья вернул не JSON: %v", err)
	}
	r.Verdict = strings.ToLower(strings.TrimSpace(r.Verdict))
	if r.Verdict != "pass" && r.Verdict != "fail" {
		return JudgeResult{}, fmt.Errorf("судья вернул неизвестный verdict %q", r.Verdict)
	}
	if r.Score < 0 {
		r.Score = 0
	}
	if r.Score > 1 {
		r.Score = 1
	}
	return r, nil
}
