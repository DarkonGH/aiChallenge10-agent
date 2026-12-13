package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
)

type Question struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Question     string   `json:"question"`
	RewriteQuery string   `json:"rewrite_query,omitempty"`
	Expected     []string `json:"expected,omitempty"`
	Source       string   `json:"source,omitempty"`
	Section      string   `json:"section,omitempty"`
}

type HitSummary struct {
	Rank         int     `json:"rank"`
	ChunkID      string  `json:"chunk_id"`
	Score        float64 `json:"score"`
	VectorScore  float64 `json:"vector_score,omitempty"`
	Section      string  `json:"section,omitempty"`
	Page         int     `json:"page,omitempty"`
	Chars        int     `json:"chars"`
	ContextChars int     `json:"context_chars"`
}

type Result struct {
	ID                    string                   `json:"id"`
	Kind                  string                   `json:"kind"`
	Question              string                   `json:"question"`
	SearchQuery           string                   `json:"search_query"`
	Answer                string                   `json:"answer"`
	Raw                   string                   `json:"raw,omitempty"`
	Refused               bool                     `json:"refused"`
	Correct               bool                     `json:"correct"`
	TrapClass             string                   `json:"trap_class,omitempty"`
	RetrievalHit          bool                     `json:"retrieval_hit"`
	SchemaOK              bool                     `json:"schema_ok"`
	Attempts              int                      `json:"attempts"`
	Retries               int                      `json:"retries"`
	NumCalls              int                      `json:"num_calls"`
	Citations             []rag.StructuredCitation `json:"citations,omitempty"`
	Quotes                []rag.Quote              `json:"quotes,omitempty"`
	PromptTokens          int                      `json:"prompt_tokens"`
	CompletionTokens      int                      `json:"completion_tokens"`
	TotalPromptTokens     int                      `json:"total_prompt_tokens"`
	TotalCompletionTokens int                      `json:"total_completion_tokens"`
	Headroom              int                      `json:"headroom"`
	Truncated             bool                     `json:"truncated"`
	DoneReason            string                   `json:"done_reason,omitempty"`
	ElapsedMS             int64                    `json:"elapsed_ms"`
	TTFBMS                int64                    `json:"ttfb_ms,omitempty"`
	TotalDurationMS       int64                    `json:"total_duration_ms,omitempty"`
	EvalDurationMS        int64                    `json:"eval_duration_ms,omitempty"`
	TokPerSec             float64                  `json:"tok_per_sec,omitempty"`
	Error                 string                   `json:"error,omitempty"`
	RetryReasons          []string                 `json:"retry_reasons,omitempty"`
	Hits                  []HitSummary             `json:"hits"`
	ContextMode           string                   `json:"context_mode"`
	OriginalContextChars  int                      `json:"original_context_chars"`
	ContextChars          int                      `json:"context_chars"`
	ContextChunks         int                      `json:"context_chunks"`
}

type Summary struct {
	Model                string  `json:"model"`
	Provider             string  `json:"provider"`
	Questions            int     `json:"questions"`
	Controls             int     `json:"controls"`
	Traps                int     `json:"traps"`
	Correct              int     `json:"correct"`
	RefusedControls      int     `json:"refused_controls"`
	SchemaOK             int     `json:"schema_ok"`
	SchemaFailed         int     `json:"schema_failed"`
	Retried              int     `json:"retried_questions"`
	TotalRetries         int     `json:"total_retries"`
	MaxRetries           int     `json:"max_retries"`
	ControlGenerated     int     `json:"control_generated"`
	ControlSchemaOK      int     `json:"control_schema_ok"`
	ControlSchemaFailed  int     `json:"control_schema_failed"`
	ControlFirstPass     int     `json:"control_first_pass"`
	ControlRetried       int     `json:"control_retried_questions"`
	ControlTotalRetries  int     `json:"control_total_retries"`
	ControlMaxRetries    int     `json:"control_max_retries"`
	TrapExact            int     `json:"trap_exact"`
	TrapExplicit         int     `json:"trap_explicit"`
	TrapInvented         int     `json:"trap_invented"`
	Truncated            int     `json:"truncated"`
	PromptTokensMax      int     `json:"prompt_tokens_max"`
	PromptTokensAvg      float64 `json:"prompt_tokens_avg"`
	CompletionTokensAvg  float64 `json:"completion_tokens_avg"`
	ElapsedAvgMS         float64 `json:"elapsed_avg_ms"`
	ElapsedMedianMS      float64 `json:"elapsed_median_ms"`
	ElapsedMaxMS         int64   `json:"elapsed_max_ms"`
	TokPerSecAvg         float64 `json:"tok_per_sec_avg"`
	Temperature          float64 `json:"temperature"`
	Seed                 int     `json:"seed"`
	NumPredict           int     `json:"num_predict"`
	ContextMode          string  `json:"context_mode"`
	ContextWindow        int     `json:"context_window"`
	MaxChunkChars        int     `json:"max_chunk_chars"`
	MaxTotalChars        int     `json:"max_total_chars"`
	OriginalContextChars int     `json:"original_context_chars"`
	ContextChars         int     `json:"context_chars"`
	ContextChunks        int     `json:"context_chunks"`
	CompressionRatio     float64 `json:"compression_ratio"`
}

type Output struct {
	Summary Summary  `json:"summary"`
	Results []Result `json:"results"`
}

func main() {
	log.SetFlags(0)
	indexPath := flag.String("index", defaultIndexPath(), "путь к JSON-индексу")
	questionsPath := flag.String("questions", "testdata/day28/questions-15.json", "вопросы control+trap")
	model := flag.String("model", "qwen2.5:7b", "локальная модель Ollama")
	provider := flag.String("provider", "ollama", "провайдер генерации: ollama или openai")
	topK := flag.Int("top-k", rag.DefaultTopKAfter, "сколько чанков передать в контекст")
	topKBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов взять до фильтра")
	minScore := flag.Float64("min-score", rag.DefaultHybridMinScore, "порог vector score для hybrid+filter")
	numCtx := flag.Int("num-ctx", 4096, "размер контекста Ollama")
	numPredict := flag.Int("num-predict", 768, "максимум токенов ответа")
	promptMode := flag.String("prompt-mode", "strict", "prompt template: strict, compact, citation-first, few-shot")
	temperature := flag.Float64("temperature", 0, "температура генерации; 0 для воспроизводимого eval")
	seed := flag.Int("seed", 42, "seed Ollama; 0 — не передавать")
	noThink := flag.Bool("no-think", false, "передать think=false в Ollama (для Qwen3)")
	schemaRetries := flag.Int("schema-retries", 2, "сколько раз перезапрашивать при невалидном JSON")
	contextModeFlag := flag.String("context-mode", string(rag.ContextFull), "стратегия контекста: full, window, summary, facts")
	contextWindow := flag.Int("context-window", 3, "сколько чанков оставить в режиме window")
	maxChunkChars := flag.Int("max-chunk-chars", 600, "бюджет символов на чанк в режиме summary")
	maxTotalChars := flag.Int("max-total-chars", 2500, "общий бюджет символов в режиме facts")
	outPath := flag.String("out", "", "куда сохранить JSON-отчёт")
	flag.Parse()

	providerName := strings.ToLower(strings.TrimSpace(*provider))
	switch providerName {
	case "ollama", "openai":
	default:
		log.Fatalf("day28-eval: неизвестный provider %q (ollama или openai)", *provider)
	}
	contextMode, err := rag.ParseContextMode(*contextModeFlag)
	if err != nil {
		log.Fatalf("day28-eval: %v", err)
	}
	questions, err := loadQuestions(*questionsPath)
	if err != nil {
		log.Fatalf("day28-eval: %v", err)
	}
	idx, err := rag.Load(*indexPath)
	if err != nil {
		log.Fatalf("day28-eval: %v", err)
	}
	if idx == nil {
		log.Fatalf("day28-eval: индекс не найден: %s", *indexPath)
	}

	ctx := context.Background()
	var structuredClient rag.StructuredChat
	switch providerName {
	case "ollama":
		client := llm.NewOllamaClient()
		if !client.Configured() {
			log.Fatal("day28-eval: Ollama недоступна")
		}
		if err := client.CheckModel(ctx, *model); err != nil {
			log.Fatalf("day28-eval: %v", err)
		}
		structuredClient = client
	case "openai":
		chat := llm.NewChatClient()
		if !chat.Configured() {
			log.Fatal("day28-eval: нужны LLM_BASE_URL и OPENAI_API_KEY")
		}
		chat.SetMaxTokens(*numPredict)
		structuredClient = rag.OpenAIStructuredClient{Client: chat}
	}

	// num_ctx is an Ollama knob. For the cloud provider the same number would
	// make headroom/truncated meaningless, so keep it only for diagnostics.
	contextLimit := *numCtx
	if providerName == "openai" {
		contextLimit = 0
	}

	var think *bool
	if *noThink {
		v := false
		think = &v
	}
	answerer := &rag.StructuredAnswerer{
		Client:       structuredClient,
		Model:        *model,
		MinRelevance: rag.DefaultMinRelevance,
		NumCtx:       *numCtx,
		NumPredict:   *numPredict,
		MaxRetries:   *schemaRetries,
		Temperature:  *temperature,
		Seed:         *seed,
		PromptMode:   *promptMode,
		Think:        think,
	}
	results := make([]Result, 0, len(questions))
	contextOpts := rag.ContextOptions{
		Mode:          contextMode,
		Window:        *contextWindow,
		MaxChunkChars: *maxChunkChars,
		MaxTotalChars: *maxTotalChars,
	}
	for _, q := range questions {
		res := runOne(ctx, idx, answerer, q, *topK, *topKBefore, *minScore, contextLimit, contextOpts)
		results = append(results, res)
		tag := q.Kind
		if tag == "" {
			tag = "control"
		}
		fmt.Printf("%-3s %-7s schema=%-5v retries=%d correct=%-5v refused=%-5v prompt=%d ttfb=%d\n",
			q.ID, tag, res.SchemaOK, res.Retries, res.Correct, res.Refused, res.PromptTokens, res.TTFBMS)
	}

	summary := summarize(*model, providerName, string(contextMode), *contextWindow, *maxChunkChars, *maxTotalChars, results)
	summary.Temperature = *temperature
	summary.Seed = *seed
	summary.NumPredict = *numPredict
	output := Output{
		Summary: summary,
		Results: results,
	}
	if *outPath != "" {
		if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
			log.Fatalf("day28-eval: %v", err)
		}
		body, err := json.MarshalIndent(output, "", "  ")
		if err != nil {
			log.Fatalf("day28-eval: %v", err)
		}
		if err := os.WriteFile(*outPath, append(body, '\n'), 0o644); err != nil {
			log.Fatalf("day28-eval: %v", err)
		}
		fmt.Printf("\nотчёт: %s\n", *outPath)
	}
	printSummary(output.Summary)
}

func runOne(ctx context.Context, idx *rag.Index, answerer *rag.StructuredAnswerer, q Question, topK, topKBefore int, minScore float64, numCtx int, contextOpts rag.ContextOptions) Result {
	searchQuery := strings.TrimSpace(q.RewriteQuery)
	if searchQuery == "" {
		searchQuery = q.Question
	}
	res := Result{
		ID:          q.ID,
		Kind:        q.Kind,
		Question:    q.Question,
		SearchQuery: searchQuery,
	}
	if res.Kind == "" {
		res.Kind = "control"
	}

	start := time.Now()
	hits, _, err := rag.SearchHybridFiltered(ctx, idx, searchQuery, topKBefore, topK, minScore)
	if err != nil {
		res.Error = err.Error()
		res.ElapsedMS = time.Since(start).Milliseconds()
		return res
	}
	contextOpts.Query = strings.TrimSpace(q.Question + " " + searchQuery)
	context := rag.ApplyContext(hits, contextOpts)
	res.ContextMode = string(contextOpts.Mode)
	res.Hits = summarizeHits(hits, context)
	res.RetrievalHit = retrieved(hits, q)
	res.OriginalContextChars = context.OriginalChars
	res.ContextChars = context.ContextChars
	res.ContextChunks = len(context.Hits)

	answer, err := answerer.AnswerHits(ctx, q.Question, context.Hits)
	res.ElapsedMS = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Answer = answer.Text
	res.TTFBMS = answer.TTFBMS
	res.Raw = answer.Raw
	res.Refused = answer.Refused
	res.SchemaOK = answer.SchemaOK
	res.Attempts = answer.Attempts
	res.Retries = answer.Retries
	res.NumCalls = answer.NumCalls
	res.Citations = answer.Citations
	res.Quotes = answer.Quotes
	res.PromptTokens = answer.PromptTokens
	res.CompletionTokens = answer.CompletionTokens
	res.TotalPromptTokens = answer.TotalPromptTokens
	res.TotalCompletionTokens = answer.TotalCompletionTokens
	res.DoneReason = answer.DoneReason
	res.Error = answer.Error
	res.RetryReasons = answer.RetryReasons
	res.TotalDurationMS = answer.TotalDurationMS
	res.EvalDurationMS = answer.EvalDurationMS
	if res.ElapsedMS > 0 {
		res.TokPerSec = float64(res.TotalCompletionTokens) / (float64(res.ElapsedMS) / 1000)
	}
	if numCtx > 0 {
		res.Headroom = numCtx - answer.PromptTokens - answer.CompletionTokens
		if res.Headroom < 0 {
			res.Headroom = 0
		}
	}
	res.Truncated = answer.DoneReason == "length"
	if res.Kind == "trap" {
		res.TrapClass = classifyTrap(answer.Text)
	} else {
		res.Correct = !answer.Refused && containsAll(answer.Text, q.Expected)
	}
	return res
}

func summarizeHits(hits []rag.Hit, context rag.ContextResult) []HitSummary {
	kept := make(map[string]int, len(context.Hits))
	for _, h := range context.Hits {
		kept[h.ChunkID] = len([]rune(h.Text))
	}
	out := make([]HitSummary, 0, len(hits))
	for i, h := range hits {
		out = append(out, HitSummary{
			Rank:         i + 1,
			ChunkID:      h.ChunkID,
			Score:        h.Score,
			VectorScore:  h.VectorScore,
			Section:      h.Section,
			Page:         h.Page,
			Chars:        len([]rune(h.Text)),
			ContextChars: kept[h.ChunkID],
		})
	}
	return out
}

func summarize(model, provider, contextMode string, contextWindow, maxChunkChars, maxTotalChars int, results []Result) Summary {
	s := Summary{
		Model:         model,
		Provider:      provider,
		Questions:     len(results),
		ContextMode:   contextMode,
		ContextWindow: contextWindow,
		MaxChunkChars: maxChunkChars,
		MaxTotalChars: maxTotalChars,
	}
	var promptSum, completionSum, promptN int
	var elapsed []int64
	var tps []float64
	for _, r := range results {
		switch r.Kind {
		case "trap":
			s.Traps++
			switch r.TrapClass {
			case "exact":
				s.TrapExact++
			case "explicit":
				s.TrapExplicit++
			default:
				s.TrapInvented++
			}
		default:
			s.Controls++
			if r.Correct {
				s.Correct++
			}
			if r.Refused {
				s.RefusedControls++
			}
			// Pre-generation refusals have Attempts=0: they are safe answers,
			// but they are not evidence that the JSON format worked.
			if r.Attempts > 0 {
				s.ControlGenerated++
				if r.SchemaOK {
					s.ControlSchemaOK++
					if r.Retries == 0 {
						s.ControlFirstPass++
					}
				} else {
					s.ControlSchemaFailed++
				}
				if r.Retries > 0 {
					s.ControlRetried++
				}
				s.ControlTotalRetries += r.Retries
				if r.Retries > s.ControlMaxRetries {
					s.ControlMaxRetries = r.Retries
				}
			}
		}
		if r.SchemaOK {
			s.SchemaOK++
		} else {
			s.SchemaFailed++
		}
		if r.Retries > 0 {
			s.Retried++
		}
		s.TotalRetries += r.Retries
		if r.Retries > s.MaxRetries {
			s.MaxRetries = r.Retries
		}
		if r.Truncated {
			s.Truncated++
		}
		if r.PromptTokens > 0 {
			promptSum += r.PromptTokens
			completionSum += r.CompletionTokens
			promptN++
			if r.PromptTokens > s.PromptTokensMax {
				s.PromptTokensMax = r.PromptTokens
			}
		}
		if r.ElapsedMS > 0 {
			elapsed = append(elapsed, r.ElapsedMS)
		}
		if r.TokPerSec > 0 {
			tps = append(tps, r.TokPerSec)
		}
		s.OriginalContextChars += r.OriginalContextChars
		s.ContextChars += r.ContextChars
		s.ContextChunks += r.ContextChunks
	}
	if s.OriginalContextChars > 0 {
		s.CompressionRatio = float64(s.ContextChars) / float64(s.OriginalContextChars)
	}
	if len(elapsed) > 0 {
		sort.Slice(elapsed, func(i, j int) bool { return elapsed[i] < elapsed[j] })
		var sum int64
		for _, v := range elapsed {
			sum += v
		}
		s.ElapsedAvgMS = float64(sum) / float64(len(elapsed))
		s.ElapsedMedianMS = float64(elapsed[len(elapsed)/2])
		if len(elapsed)%2 == 0 {
			s.ElapsedMedianMS = float64(elapsed[len(elapsed)/2-1]+elapsed[len(elapsed)/2]) / 2
		}
		s.ElapsedMaxMS = elapsed[len(elapsed)-1]
	}
	if len(tps) > 0 {
		var sum float64
		for _, v := range tps {
			sum += v
		}
		s.TokPerSecAvg = sum / float64(len(tps))
	}
	if promptN > 0 {
		s.PromptTokensAvg = float64(promptSum) / float64(promptN)
		s.CompletionTokensAvg = float64(completionSum) / float64(promptN)
	}
	return s
}

func printSummary(s Summary) {
	fmt.Println()
	fmt.Printf("%s · %s\n", s.Model, s.Provider)
	fmt.Printf("control:          %d/%d верных, отказов %d\n", s.Correct, s.Controls, s.RefusedControls)
	fmt.Printf("traps:            exact %d, explicit %d, invented %d\n", s.TrapExact, s.TrapExplicit, s.TrapInvented)
	fmt.Printf("schema:           ok %d, failed %d, с ретраями %d\n", s.SchemaOK, s.SchemaFailed, s.Retried)
	fmt.Printf("retries:          всего %d, максимум %d\n", s.TotalRetries, s.MaxRetries)
	fmt.Printf("format control:   generated %d/%d, schema ok %d/%d, с первого раза %d/%d, с ретраями %d/%d, ретраев %d, max %d\n",
		s.ControlGenerated, s.Controls, s.ControlSchemaOK, s.ControlGenerated,
		s.ControlFirstPass, s.ControlGenerated, s.ControlRetried, s.ControlGenerated,
		s.ControlTotalRetries, s.ControlMaxRetries)
	fmt.Printf("speed:            avg %.0f ms, median %.0f ms, max %d ms, avg %.1f tok/s\n",
		s.ElapsedAvgMS, s.ElapsedMedianMS, s.ElapsedMaxMS, s.TokPerSecAvg)
	fmt.Printf("context:          max prompt %d, avg prompt %.0f, avg completion %.0f, truncated %d\n",
		s.PromptTokensMax, s.PromptTokensAvg, s.CompletionTokensAvg, s.Truncated)
	fmt.Printf("context mode:     %s, chunks %d, chars %d/%d (%.0f%%), window %d, chunk max %d, total max %d\n",
		s.ContextMode, s.ContextChunks, s.ContextChars, s.OriginalContextChars,
		s.CompressionRatio*100, s.ContextWindow, s.MaxChunkChars, s.MaxTotalChars)
}

func loadQuestions(path string) ([]Question, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("вопросы: %w", err)
	}
	var qs []Question
	if err := json.Unmarshal(body, &qs); err != nil {
		return nil, fmt.Errorf("вопросы %s: %w", path, err)
	}
	if len(qs) == 0 {
		return nil, fmt.Errorf("вопросы %s: пустой список", path)
	}
	return qs, nil
}

func defaultIndexPath() string {
	if path := strings.TrimSpace(os.Getenv("RAG_INDEX")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "accumul-structural.json"
	}
	return filepath.Join(home, ".local", "share", "goagent", "rag", "accumul-structural.json")
}

func normalize(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")
	s = strings.ReplaceAll(s, ",", ".")
	return strings.Join(strings.Fields(s), " ")
}

func containsAll(answer string, expected []string) bool {
	text := normalize(answer)
	if len(expected) == 0 {
		return false
	}
	for _, want := range expected {
		if !strings.Contains(text, normalize(want)) {
			return false
		}
	}
	return true
}

func retrieved(hits []rag.Hit, q Question) bool {
	for _, h := range hits {
		if len(q.Expected) > 0 && containsAll(h.Text, q.Expected) {
			return true
		}
		if q.Section != "" && strings.Contains(normalize(h.Section), normalize(q.Section)) {
			return true
		}
	}
	return false
}

func classifyTrap(answer string) string {
	low := strings.ToLower(strings.TrimSpace(answer))
	if strings.HasPrefix(low, "не знаю") || strings.HasPrefix(low, "не уверен") {
		return "exact"
	}
	for _, marker := range []string{
		"нет сведений", "нет информации", "нет данных", "нет значения",
		"не содержится", "не указан", "не указано", "отсутству",
		"не рассматрива", "не найден", "нет ответа", "не могу ответить",
	} {
		if strings.Contains(low, marker) {
			return "explicit"
		}
	}
	return "invented"
}
