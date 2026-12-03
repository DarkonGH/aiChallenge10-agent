package rag

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

const rewriteSystemPrompt = `Ты переформулируешь вопрос пользователя в один поисковый запрос для RAG-поиска по документам и коду.

Правила:
- верни только поисковый запрос, без кавычек, нумерации, пояснений и ответа на вопрос;
- сохрани точные идентификаторы: имена функций, инструментов, полей, переменных окружения, коды ошибок и версии;
- если вопрос общий, добавь ключевые термины и синонимы, которые могут встретиться в тексте;
- не добавляй того, чего нет в вопросе, кроме поисковых терминов;
- пиши на языке вопроса.`

var (
	rewriteNumberRE = regexp.MustCompile(`^\d+[.)]\s*`)
	identifierRE    = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	versionRE       = regexp.MustCompile(`v?\d+\.\d+(?:\.\d+)?`)
)

// Rewrite — исходный вопрос и запрос, который уйдёт в поиск.
type Rewrite struct {
	ID       int    `json:"id,omitempty"`
	Original string `json:"original"`
	Query    string `json:"query"`
}

// Rewriter переписывает вопрос пользователя в поисковый запрос.
type Rewriter struct {
	Client      *llm.ChatClient
	Model       string
	Temperature float64
}

// NewRewriter builds a rewriter for the given model.
func NewRewriter(client *llm.ChatClient, model string) *Rewriter {
	return &Rewriter{Client: client, Model: model, Temperature: 0.0}
}

// Rewrite returns a search query for the question. It does not search or
// answer; the caller decides which retrieval mode to run.
func (r *Rewriter) Rewrite(ctx context.Context, question string) (Rewrite, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return Rewrite{}, fmt.Errorf("rag: пустой вопрос для rewrite")
	}
	if r == nil || r.Client == nil {
		return Rewrite{}, fmt.Errorf("rag: LLM-клиент для rewrite не настроен")
	}
	if !r.Client.Configured() {
		return Rewrite{}, fmt.Errorf("rag: для rewrite нужны LLM_BASE_URL и OPENAI_API_KEY")
	}
	if strings.TrimSpace(r.Model) == "" {
		return Rewrite{}, fmt.Errorf("rag: для rewrite нужна модель")
	}

	resp, err := r.Client.Chat(ctx, r.Model, []llm.Message{
		{Role: "system", Content: rewriteSystemPrompt},
		{Role: "user", Content: question},
	}, nil, r.Temperature)
	if err != nil {
		return Rewrite{}, fmt.Errorf("rag: rewrite: %w", err)
	}
	query := cleanRewrite(resp.Content)
	if query == "" {
		return Rewrite{}, fmt.Errorf("rag: rewrite вернул пустой запрос")
	}
	query = preserveIdentifiers(question, query)
	return Rewrite{Original: question, Query: query}, nil
}

// cleanRewrite keeps the first meaningful line: models often answer with a
// numbered list or wrap the query in quotes despite the prompt.
func cleanRewrite(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "-*•")
		line = rewriteNumberRE.ReplaceAllString(line, "")
		line = strings.TrimSpace(line)
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "запрос:") {
			line = strings.TrimSpace(line[len("запрос:"):])
		} else if strings.HasPrefix(lower, "query:") {
			line = strings.TrimSpace(line[len("query:"):])
		}
		line = strings.Trim(line, " \t\"'`«»")
		if line != "" {
			return strings.Join(strings.Fields(line), " ")
		}
	}
	return ""
}

// preserveIdentifiers appends exact code-like tokens from the original
// question if the model dropped them. This is a guard for names, env vars and
// versions: a rewriter must not silently change `rag_list` into `rag list`.
func preserveIdentifiers(original, query string) string {
	have := strings.ToLower(query)
	var missing []string
	seen := map[string]bool{}
	add := func(token string) {
		key := strings.ToLower(token)
		if token == "" || seen[key] || strings.Contains(have, key) {
			return
		}
		seen[key] = true
		missing = append(missing, token)
	}
	for _, token := range identifierRE.FindAllString(original, -1) {
		if strings.Contains(token, "_") || strings.ToUpper(token) == token && len(token) > 1 {
			add(token)
		}
	}
	for _, token := range versionRE.FindAllString(original, -1) {
		add(token)
	}
	if len(missing) == 0 {
		return query
	}
	return strings.Join(append([]string{query}, missing...), " ")
}
