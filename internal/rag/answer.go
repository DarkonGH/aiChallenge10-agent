package rag

import (
	"context"
	"fmt"
	"strings"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

// Answerer выполняет RAG-цикл: вопрос → поиск чанков → prompt → LLM.
const (
	// DefaultMinRelevance is the cosine floor for a context that may answer.
	// Below it the answerer must refuse instead of guessing from general
	// knowledge.
	DefaultMinRelevance = 0.60
	// RefusalText is used when retrieval found no sufficiently relevant
	// context. It deliberately contains "Не знаю" so trap questions can be
	// counted deterministically.
	RefusalText = "Не знаю. В найденных фрагментах нет ответа на этот вопрос. Уточните, пожалуйста, вопрос или укажите раздел документа."
	// minLexicalRelevance keeps BM25 noise from bypassing the cosine floor.
	// Exact identifiers score well above this on the code index.
	minLexicalRelevance = 5.0
)

type Answerer struct {
	Client       *llm.ChatClient
	Model        string
	TopK         int
	MinRelevance float64
}

// Answer — ответ модели и чанки, которые были переданы в контекст.
type Answer struct {
	Question string  `json:"question"`
	Text     string  `json:"answer"`
	Sources  []Hit   `json:"sources"`
	Quotes   []Quote `json:"quotes"`
	Refused  bool    `json:"refused,omitempty"`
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
		if a.MinRelevance > 0 {
			return &Answer{Question: question, Text: RefusalText, Refused: true}, nil
		}
		return nil, fmt.Errorf("rag: не найдено релевантных чанков")
	}
	if a.MinRelevance > 0 && WeakContext(hits, a.MinRelevance) {
		return &Answer{
			Question: question,
			Text:     RefusalText,
			Sources:  hits,
			Refused:  true,
		}, nil
	}

	resp, err := a.Client.Chat(ctx, a.Model, buildMessages(question, hits), nil, 0.2)
	if err != nil {
		return nil, fmt.Errorf("rag: LLM: %w", err)
	}
	text := strings.TrimSpace(resp.Content)
	quotes := BuildQuotesForAnswer(question, text, hits, 0)
	if IsRefusalAnswer(text) {
		// A refusal has no supported facts, so a citation block would be
		// misleading even if retrieval returned some chunks.
		return &Answer{
			Question: question,
			Text:     StripCitationMarkers(StripCitationBlock(text)),
			Sources:  hits,
			Refused:  true,
		}, nil
	}
	text = appendCitations(text, hits, quotes)
	return &Answer{
		Question: question,
		Text:     text,
		Sources:  hits,
		Quotes:   quotes,
	}, nil
}

// IsRefusalAnswer reports whether the model explicitly refused to answer.
// Models often phrase this as "В документах нет..." instead of starting with
// "Не знаю", so the first sentence is checked for a document-level negation.
func IsRefusalAnswer(text string) bool {
	low := strings.ToLower(strings.TrimSpace(text))
	if strings.HasPrefix(low, "не знаю") || strings.HasPrefix(low, "не уверен") {
		return true
	}
	head := low
	if len([]rune(head)) > 320 {
		head = string([]rune(head)[:320])
	}
	if strings.HasPrefix(strings.TrimSpace(head), "нет ") || strings.HasPrefix(strings.TrimSpace(head), "нет,") {
		return true
	}
	if strings.Contains(head, "документ") {
		for _, marker := range []string{" нет", "нет ", "нет.", "не указан", "не содержится", "отсутству", "не найден"} {
			if strings.Contains(head, marker) {
				return true
			}
		}
	}
	return false
}

// WeakContext reports whether retrieval found no sufficiently strong vector
// match and no strong lexical match. A lexical hit is allowed to bypass the
// cosine floor because exact identifiers can legitimately have low cosine.
func WeakContext(hits []Hit, minScore float64) bool {
	if minScore <= 0 {
		return len(hits) == 0
	}
	if len(hits) == 0 {
		return true
	}
	best := 0.0
	hasLexical := false
	for _, h := range hits {
		score := h.VectorScore
		if score == 0 {
			score = h.Score
		}
		if score > best {
			best = score
		}
		if h.LexicalScore >= minLexicalRelevance {
			hasLexical = true
		}
	}
	return best < minScore && !hasLexical
}

// appendCitations makes sources and quotes visible in the answer itself, not
// only in the JSON side fields. The model's own vague "Источники: [doc, стр. N]"
// trailer is removed first so the answer does not contain two source lists.
func appendCitations(text string, hits []Hit, quotes []Quote) string {
	text = stripModelSources(text)
	// If the model marked specific chunks, list only those: unused top-k
	// chunks are context, not sources for this answer.
	block := ""
	if used := CitationNumbers(text); len(used) > 0 {
		picked := SelectQuotesForAnswer(text, quotes)
		if len(picked) > 0 {
			text, picked = CompactCitationMap(text, picked)
			block = FormatCitationMap(picked)
		}
		// Selection can be empty for a very short answer whose words do not
		// overlap the quote; fall back to the model's own numbering.
		if block == "" {
			block = FormatCitationsUsed(quotes, used)
		}
	}
	if block == "" {
		block = FormatCitations(hits, quotes)
	}
	if block == "" {
		return text
	}
	return strings.TrimSpace(text) + "\n\n" + block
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
