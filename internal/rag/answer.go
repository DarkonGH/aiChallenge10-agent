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
	Question string `json:"question"`
	Text     string `json:"answer"`
	Sources  []Hit  `json:"sources"`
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
	return &Answer{
		Question: question,
		Text:     strings.TrimSpace(resp.Content),
		Sources:  hits,
	}, nil
}
