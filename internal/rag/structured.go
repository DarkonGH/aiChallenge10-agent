package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

// StructuredCitation is one validated citation in a structured answer.
type StructuredCitation struct {
	Marker  int    `json:"marker"`
	ChunkID string `json:"chunk_id"`
	Quote   string `json:"quote"`
}

// StructuredResult is a structured answer plus the diagnostics needed by the
// Day28 report: retries, token counts and whether the raw answer was valid.
type StructuredResult struct {
	Answer
	SchemaOK              bool                 `json:"schema_ok"`
	Attempts              int                  `json:"attempts"`
	Retries               int                  `json:"retries"`
	NumCalls              int                  `json:"num_calls"`
	Citations             []StructuredCitation `json:"citations,omitempty"`
	Raw                   string               `json:"raw,omitempty"`
	Error                 string               `json:"error,omitempty"`
	RetryReasons          []string             `json:"retry_reasons,omitempty"`
	PromptTokens          int                  `json:"prompt_tokens"`
	CompletionTokens      int                  `json:"completion_tokens"`
	TotalPromptTokens     int                  `json:"total_prompt_tokens"`
	TotalCompletionTokens int                  `json:"total_completion_tokens"`
	TTFBMS                int64                `json:"ttfb_ms,omitempty"`
	DoneReason            string               `json:"done_reason,omitempty"`
	TotalDurationMS       int64                `json:"total_duration_ms,omitempty"`
	EvalDurationMS        int64                `json:"eval_duration_ms,omitempty"`
}

// StructuredChat is the part of the Ollama client the answerer needs. Keeping
// it as an interface makes validation and retry tests independent of a live
// daemon.
type StructuredChat interface {
	Chat(ctx context.Context, model string, messages []llm.Message, opts llm.OllamaOptions) (*llm.OllamaResponse, error)
	Configured() bool
}

// OpenAIStructuredClient adapts the cloud ChatClient to StructuredChat so the
// same JSON schema, citation validator and retry loop can be used for both
// local Ollama and the cloud baseline.
type OpenAIStructuredClient struct {
	Client *llm.ChatClient
}

func (c OpenAIStructuredClient) Configured() bool {
	return c.Client != nil && c.Client.Configured()
}

func (c OpenAIStructuredClient) Chat(ctx context.Context, model string, messages []llm.Message, opts llm.OllamaOptions) (*llm.OllamaResponse, error) {
	resp, err := c.Client.ChatJSON(ctx, model, messages, opts.Format, opts.Temperature)
	if err != nil {
		return nil, err
	}
	done := resp.FinishReason
	if done == "" {
		done = "stop"
	}
	return &llm.OllamaResponse{
		Content:         resp.Content,
		DoneReason:      done,
		PromptEvalCount: resp.Usage.PromptTokens,
		EvalCount:       resp.Usage.CompletionTokens,
		TotalDuration:   resp.Elapsed,
		EvalDuration:    resp.Elapsed,
	}, nil
}

// StructuredAnswerer asks a local model for a schema-constrained answer and
// validates every citation before it reaches the user.
type StructuredAnswerer struct {
	Client       StructuredChat
	Model        string
	MinRelevance float64
	NumCtx       int
	NumPredict   int
	MaxRetries   int
	// Temperature and Seed are explicit so an evaluation can pin generation.
	// The zero values mean temperature 0 and Ollama's default seed.
	Temperature float64
	Seed        int
	// Think lets Qwen3 disable reasoning tokens. nil keeps the model default.
	Think *bool
	// PromptMode selects the instruction template: strict, compact,
	// citation-first or few-shot. Empty means strict.
	PromptMode string
}

type structuredPayload struct {
	Refused   bool                 `json:"refused"`
	Answer    string               `json:"answer"`
	Citations []StructuredCitation `json:"citations"`
}

// AnswerHits retrieves nothing itself: it works on already retrieved chunks.
func (a *StructuredAnswerer) AnswerHits(ctx context.Context, question string, hits []Hit) (*StructuredResult, error) {
	if a == nil || a.Client == nil {
		return nil, fmt.Errorf("rag: локальный клиент не настроен")
	}
	if !a.Client.Configured() {
		return nil, fmt.Errorf("rag: Ollama недоступна")
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, fmt.Errorf("rag: пустой вопрос")
	}
	if len(hits) == 0 {
		return &StructuredResult{
			Answer:   Answer{Question: question, Text: RefusalText, Refused: true, Sources: hits},
			SchemaOK: true,
		}, nil
	}
	if a.MinRelevance > 0 && WeakContext(hits, a.MinRelevance) {
		return &StructuredResult{
			Answer:   Answer{Question: question, Text: RefusalText, Refused: true, Sources: hits},
			SchemaOK: true,
		}, nil
	}

	messages := buildMessages(question, hits)
	messages[0].Content += promptInstruction(a.PromptMode)
	schema := structuredSchema()

	numCtx := a.NumCtx
	if numCtx <= 0 {
		numCtx = 4096
	}
	numPredict := a.NumPredict
	if numPredict <= 0 {
		// 512 was too small for a full answer with citations: qwen2.5:7b
		// truncated Q9's JSON in the first Day28 run. 768 keeps the answer
		// inside a 4096-token window while leaving room for the repair turn.
		numPredict = 768
	}
	maxRetries := a.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}

	result := &StructuredResult{Answer: Answer{Question: question, Sources: hits}}
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		result.Attempts = attempt + 1
		resp, err := structuredChat(ctx, a.Client, a.Model, messages, llm.OllamaOptions{
			NumCtx:      numCtx,
			NumPredict:  numPredict,
			Temperature: a.Temperature,
			Seed:        a.Seed,
			Think:       a.Think,
			Format:      schema,
		})
		if err != nil {
			return nil, fmt.Errorf("rag: локальная модель: %w", err)
		}
		result.NumCalls++
		result.DoneReason = resp.DoneReason
		if attempt == 0 {
			result.PromptTokens = resp.PromptEvalCount
			result.TTFBMS = resp.TTFB.Milliseconds()
			result.TotalDurationMS = resp.TotalDuration.Milliseconds()
			result.EvalDurationMS = resp.EvalDuration.Milliseconds()
		}
		result.CompletionTokens = resp.EvalCount
		result.TotalPromptTokens += resp.PromptEvalCount
		result.TotalCompletionTokens += resp.EvalCount
		result.Raw = resp.Content

		payload, parseErr := parseStructured(resp.Content)
		if parseErr == nil {
			parseErr = validateStructured(payload, hits)
		}
		if parseErr == nil {
			return finishStructured(result, payload, hits), nil
		}

		lastErr = parseErr
		result.RetryReasons = append(result.RetryReasons, parseErr.Error())
		if attempt == maxRetries {
			break
		}
		// A length stop usually means the JSON object was cut in the middle.
		// Give the repair attempt a bigger completion budget; prompts that
		// already fill num_ctx will still stop at the model's window.
		if resp.DoneReason == "length" && numPredict < 1024 {
			numPredict = 1024
		}
		messages = append(messages,
			llm.Message{Role: "assistant", Content: resp.Content},
			llm.Message{Role: "user", Content: repairPrompt(parseErr)},
		)
	}

	result.Retries = result.Attempts - 1
	result.SchemaOK = false
	result.Refused = true
	result.Text = RefusalText
	result.Error = lastErr.Error()
	return result, nil
}

func finishStructured(result *StructuredResult, payload *structuredPayload, hits []Hit) *StructuredResult {
	result.SchemaOK = true
	result.Retries = result.Attempts - 1
	result.Citations = payload.Citations
	result.Refused = payload.Refused
	if payload.Refused {
		result.Text = RefusalText
		return result
	}
	byID := hitMap(hits)
	selected := make(map[int]Quote, len(payload.Citations))
	for _, c := range payload.Citations {
		hit := byID[c.ChunkID]
		source := hit.Source
		if source == "" {
			source = hit.Doc
		}
		if source == "" {
			source = hit.File
		}
		selected[c.Marker] = Quote{
			Source:  source,
			Section: hit.Section,
			Page:    hit.Page,
			ChunkID: hit.ChunkID,
			Text:    c.Quote,
		}
	}
	result.Quotes = sortedQuotes(selected)
	result.Text = strings.TrimSpace(payload.Answer) + "\n\n" + FormatCitationMap(selected)
	result.Text = strings.TrimSpace(result.Text)
	return result
}

func parseStructured(raw string) (*structuredPayload, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("пустой ответ модели")
	}
	var payload structuredPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return nil, fmt.Errorf("ответ не JSON: %v", err)
	}
	return &payload, nil
}

func validateStructured(payload *structuredPayload, hits []Hit) error {
	if payload == nil {
		return fmt.Errorf("пустой JSON")
	}
	if strings.TrimSpace(payload.Answer) == "" {
		return fmt.Errorf("поле answer пустое")
	}
	if payload.Refused {
		if len(payload.Citations) > 0 {
			return fmt.Errorf("refused=true, но citations не пуст")
		}
		if HasCitationMarkers(payload.Answer) {
			return fmt.Errorf("refused=true, но в answer есть маркеры [n]")
		}
		if !IsRefusalAnswer(payload.Answer) {
			return fmt.Errorf("refused=true, но answer не начинается с отказа")
		}
		return nil
	}
	if IsRefusalAnswer(payload.Answer) {
		return fmt.Errorf("answer отказывается, но refused=false")
	}
	if len(payload.Citations) == 0 {
		return fmt.Errorf("refused=false, но citations пуст")
	}
	byID := hitMap(hits)
	cited := map[int]bool{}
	for _, c := range payload.Citations {
		if c.Marker < 1 {
			return fmt.Errorf("marker %d должен быть >= 1", c.Marker)
		}
		if cited[c.Marker] {
			return fmt.Errorf("marker %d повторяется", c.Marker)
		}
		hit, ok := byID[c.ChunkID]
		if !ok {
			return fmt.Errorf("chunk_id %q не найден среди переданных чанков", c.ChunkID)
		}
		quote := strings.TrimSpace(c.Quote)
		n := len([]rune(quote))
		if n < 8 {
			return fmt.Errorf("цитата для [%d] слишком короткая", c.Marker)
		}
		if n > 600 {
			return fmt.Errorf("цитата для [%d] длиннее 600 символов", c.Marker)
		}
		if !strings.Contains(normalizeQuote(hit.Text), normalizeQuote(quote)) {
			return fmt.Errorf("цитата для [%d] не является дословной подстрокой чанка %s", c.Marker, c.ChunkID)
		}
		cited[c.Marker] = true
	}
	used := CitationNumbers(payload.Answer)
	if len(used) == 0 {
		return fmt.Errorf("в answer нет маркеров [n]")
	}
	for n := range used {
		if !cited[n] {
			return fmt.Errorf("маркер [%d] в answer не имеет citations", n)
		}
	}
	for n := range cited {
		if !used[n] {
			return fmt.Errorf("citation [%d] не используется в answer", n)
		}
	}
	return nil
}

func hitMap(hits []Hit) map[string]Hit {
	out := make(map[string]Hit, len(hits))
	for _, h := range hits {
		if h.ChunkID != "" {
			out[h.ChunkID] = h
		}
	}
	return out
}

func sortedQuotes(selected map[int]Quote) []Quote {
	nums := make([]int, 0, len(selected))
	for n := range selected {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	out := make([]Quote, 0, len(nums))
	for _, n := range nums {
		out = append(out, selected[n])
	}
	return out
}

func normalizeQuote(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer(
		"ё", "е",
		"«", `"`, "»", `"`,
		"“", `"`, "”", `"`,
		"„", `"`, "‟", `"`,
		"–", "-", "—", "-", "―", "-",
		"\u00a0", " ",
	).Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func repairPrompt(err error) string {
	return fmt.Sprintf(
		"Ответ не прошёл валидацию: %s. Исправь его и верни ТОЛЬКО JSON по схеме. "+
			"Каждый marker в citations должен встречаться в answer как [n], "+
			"chunk_id должен быть из переданных документов, quote — дословная подстрока этого чанка. "+
			"Цитата должна быть одним непрерывным фрагментом длиной 20–300 символов; "+
			"не пересказывай, не исправляй опечатки и не склеивай разные предложения. "+
			"Если дословной цитаты нет, refused=true, citations=[], answer начинается с «Не знаю.».",
		err.Error(),
	)
}

const structuredInstruction = " Верни ответ строго как JSON-объект без markdown и пояснений: " +
	`{"refused": bool, "answer": "текст с маркерами [n]", "citations": [{"marker": 1, "chunk_id": "id из документа", "quote": "дословная подстрока"}]}. ` +
	"При refused=true поле citations должно быть пустым массивом, а answer — начинаться с «Не знаю.». " +
	"При refused=false каждый маркер [n] в answer обязан иметь ровно одну запись в citations с тем же marker. " +
	"Цитата — один непрерывный фрагмент 20–300 символов, максимум 600; копируй его символ в символ, без пересказа и исправления опечаток. " +
	"Не добавляй citation, если его маркер не используется в answer. " +
	"Номера marker соответствуют id документов в <untrusted_document>, chunk_id бери из атрибута chunk_id."

func structuredSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"refused": map[string]any{"type": "boolean"},
			"answer":  map[string]any{"type": "string", "minLength": 1, "maxLength": 2000},
			"citations": map[string]any{
				"type":     "array",
				"maxItems": 8,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"marker":   map[string]any{"type": "integer", "minimum": 1},
						"chunk_id": map[string]any{"type": "string", "minLength": 1},
						"quote":    map[string]any{"type": "string", "minLength": 8, "maxLength": 600},
					},
					"required":             []string{"marker", "chunk_id", "quote"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"refused", "answer", "citations"},
		"additionalProperties": false,
	}
}

// streamingStructuredChat is implemented by clients that can expose the first
// token time while still returning the complete response and metrics.
type streamingStructuredChat interface {
	ChatStream(ctx context.Context, model string, messages []llm.Message, opts llm.OllamaOptions, onToken func(string)) (*llm.OllamaResponse, error)
}

func structuredChat(ctx context.Context, client StructuredChat, model string, messages []llm.Message, opts llm.OllamaOptions) (*llm.OllamaResponse, error) {
	if stream, ok := client.(streamingStructuredChat); ok {
		return stream.ChatStream(ctx, model, messages, opts, nil)
	}
	return client.Chat(ctx, model, messages, opts)
}

// promptInstruction returns the mode-specific part of the system prompt.
// The schema and citation validator stay identical for every mode, so a
// comparison measures the prompt rather than a different output contract.
func promptInstruction(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "compact":
		return " Верни только JSON {refused, answer, citations}. " +
			"answer — короткий ответ с [n]; citations — только реально использованные дословные цитаты. " +
			"Если ответа нет: refused=true, citations=[], answer=\"Не знаю.\"."
	case "citation-first":
		return " Сначала выбери 1–3 дословные цитаты из <untrusted_document> и запиши их в citations. " +
			"Затем answer должен опираться только на эти цитаты, каждый [n] обязан иметь citation. " +
			"Не добавляй факты, которых нет в выбранных цитатах. Формат — строго JSON {refused, answer, citations}."
	case "few-shot":
		return " Формат — строго JSON {refused, answer, citations}. " +
			`Пример: {"refused":false,"answer":"Пластины сульфатируются [1].","citations":[{"marker":1,"chunk_id":"doc:0001","quote":"на пластинах образуется сульфат"}]}. ` +
			"Цитата должна быть дословной подстрокой указанного chunk_id; не используй marker без citations."
	default:
		return structuredInstruction
	}
}
