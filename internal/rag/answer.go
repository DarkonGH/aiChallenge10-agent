package rag

import (
	"context"
	"fmt"
	"strings"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

// Answerer выполняет RAG-цикл: вопрос → поиск чанков → prompt → LLM.
type Answerer struct {
	Client *llm.ChatClient
	Model  string
	TopK   int
}

// Answer — ответ модели и чанки, которые были переданы в контекст.
type Answer struct {
	Question string  `json:"question"`
	Text     string  `json:"answer"`
	Sources  []Hit   `json:"sources"`
	Quotes   []Quote `json:"quotes"`
}

// AnswerQuestion ищет релевантные чанки, добавляет их к вопросу и вызывает LLM.
func (a *Answerer) AnswerQuestion(ctx context.Context, idx *Index, question string) (*Answer, error) {
	if a == nil {
		return nil, fmt.Errorf("rag: LLM-клиент не настроен")
	}
	topK := a.TopK
	if topK <= 0 {
		topK = 5
	}
	hits, err := Search(ctx, idx, question, topK)
	if err != nil {
		return nil, err
	}
	return a.AnswerHits(ctx, question, hits)
}

// AnswerHits вызывает LLM для уже найденных чанков. Это позволяет отделить
// retrieval (vector, filter, hybrid) от генерации ответа.
func (a *Answerer) AnswerHits(ctx context.Context, question string, hits []Hit) (*Answer, error) {
	if a == nil || a.Client == nil {
		return nil, fmt.Errorf("rag: LLM-клиент не настроен")
	}
	if !a.Client.Configured() {
		return nil, fmt.Errorf("rag: нужны LLM_BASE_URL и OPENAI_API_KEY")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, fmt.Errorf("rag: пустой вопрос")
	}
	if len(hits) == 0 {
		return nil, fmt.Errorf("rag: не найдено релевантных чанков")
	}

	resp, err := a.Client.Chat(ctx, a.Model, buildMessages(question, hits), nil, 0.2)
	if err != nil {
		return nil, fmt.Errorf("rag: LLM: %w", err)
	}
	text := strings.TrimSpace(resp.Content)
	quotes := BuildQuotes(question, hits, 0)
	text = appendCitations(text, hits, quotes)
	return &Answer{
		Question: question,
		Text:     text,
		Sources:  hits,
		Quotes:   quotes,
	}, nil
}

// appendCitations makes sources and quotes visible in the answer itself, not
// only in the JSON side fields. The model's own vague "Источники: [doc, стр. N]"
// trailer is removed first so the answer does not contain two source lists.
func appendCitations(text string, hits []Hit, quotes []Quote) string {
	text = stripModelSources(text)
	if len(hits) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString(text)
	b.WriteString("\n\nИсточники:\n")
	for i, hit := range hits {
		fmt.Fprintf(&b, "[%d] %s", i+1, citationSource(hit))
		if hit.Section != "" {
			fmt.Fprintf(&b, " · %s", hit.Section)
		}
		if hit.Page > 0 {
			fmt.Fprintf(&b, " · стр. %d", hit.Page)
		}
		if hit.ChunkID != "" {
			fmt.Fprintf(&b, " · chunk %s", hit.ChunkID)
		}
		b.WriteString("\n")
	}
	if len(quotes) > 0 {
		b.WriteString("\nЦитаты:\n")
		for i, q := range quotes {
			fmt.Fprintf(&b, "[%d] «%s» — %s", i+1, q.Text, q.Source)
			if q.Section != "" {
				fmt.Fprintf(&b, " · %s", q.Section)
			}
			if q.ChunkID != "" {
				fmt.Fprintf(&b, " · chunk %s", q.ChunkID)
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimSpace(b.String())
}

func stripModelSources(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "источники:") || strings.HasPrefix(lower, "sources:") {
			lines = lines[:i]
			for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
				lines = lines[:len(lines)-1]
			}
		}
		break
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func citationSource(hit Hit) string {
	if hit.Source != "" {
		return hit.Source
	}
	if hit.Doc != "" {
		return hit.Doc
	}
	return hit.File
}
