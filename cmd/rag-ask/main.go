package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
)

type askOutput struct {
	Question    string         `json:"question"`
	SearchQuery string         `json:"search_query,omitempty"`
	Rewrite     *rag.Rewrite   `json:"rewrite,omitempty"`
	Answer      string         `json:"answer"`
	Refused     bool           `json:"refused,omitempty"`
	Sources     []rag.Hit      `json:"sources"`
	Quotes      []rag.Quote    `json:"quotes"`
	Pipeline    any            `json:"pipeline"`
	Provider    string         `json:"provider,omitempty"`
	Structured  *askStructured `json:"structured,omitempty"`
	Context     *askContext    `json:"context,omitempty"`
}

type askContext struct {
	Mode          string                  `json:"mode"`
	Chunks        int                     `json:"chunks"`
	OriginalChars int                     `json:"original_chars"`
	ContextChars  int                     `json:"context_chars"`
	Stats         []rag.ChunkContextStats `json:"stats,omitempty"`
}

type askStructured struct {
	SchemaOK         bool                     `json:"schema_ok"`
	Attempts         int                      `json:"attempts"`
	Retries          int                      `json:"retries"`
	NumCalls         int                      `json:"num_calls"`
	Citations        []rag.StructuredCitation `json:"citations,omitempty"`
	PromptTokens     int                      `json:"prompt_tokens"`
	CompletionTokens int                      `json:"completion_tokens"`
	DoneReason       string                   `json:"done_reason,omitempty"`
	Error            string                   `json:"error,omitempty"`
}

func main() {
	log.SetFlags(0)
	indexPath := flag.String("index", rag.DefaultIndexPath(), "путь к JSON-индексу")
	question := flag.String("question", "", "вопрос по проиндексированным документам")
	mode := flag.String("mode", rag.DefaultMode, "режим поиска: vector, filter, lexical, hybrid или hybrid+filter")
	topK := flag.Int("top-k", rag.DefaultTopKAfter, "сколько чанков передать в контекст (алиас top-k-after)")
	topKAfter := flag.Int("top-k-after", 0, "сколько чанков оставить после фильтра")
	topKBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов взять до фильтра")
	minScore := flag.Float64("min-score", rag.DefaultHybridMinScore, "порог similarity для mode=filter и hybrid+filter")
	minRelevance := flag.Float64("min-relevance", rag.DefaultMinRelevance, "ниже этого порога ответить «Не знаю» вместо генерации")
	rewriteFlag := flag.Bool("rewrite", false, "переформулировать вопрос перед поиском")
	model := flag.String("model", os.Getenv("LLM_MODEL"), "модель для ответа и rewrite")
	provider := flag.String("provider", "openai", "провайдер генерации: openai или ollama")
	structured := flag.Bool("structured", false, "строгая JSON-схема и валидация (для ollama)")
	numCtx := flag.Int("num-ctx", 4096, "размер контекста Ollama")
	numPredict := flag.Int("num-predict", 768, "максимум токенов ответа Ollama")
	temperature := flag.Float64("temperature", 0, "температура генерации; 0 для воспроизводимого ответа")
	seed := flag.Int("seed", 42, "seed Ollama; 0 — не передавать")
	noThink := flag.Bool("no-think", false, "передать think=false в Ollama (для Qwen3)")
	schemaRetries := flag.Int("schema-retries", 2, "сколько раз перезапрашивать при невалидном JSON")
	contextModeFlag := flag.String("context-mode", string(rag.ContextFull), "стратегия контекста: full, window, summary, facts")
	contextWindow := flag.Int("context-window", 3, "сколько чанков оставить в режиме window")
	maxChunkChars := flag.Int("max-chunk-chars", 600, "бюджет символов на чанк в режиме summary")
	maxTotalChars := flag.Int("max-total-chars", 1800, "общий бюджет символов в режиме facts")
	flag.Parse()

	if *question == "" {
		log.Fatal("rag-ask: нужен -question")
	}
	if *model == "" {
		log.Fatal("rag-ask: нужен -model или LLM_MODEL")
	}
	providerName := strings.ToLower(strings.TrimSpace(*provider))
	switch providerName {
	case "openai", "ollama":
	default:
		log.Fatalf("rag-ask: неизвестный провайдер %q (openai или ollama)", *provider)
	}

	modeName := strings.ToLower(strings.TrimSpace(*mode))
	switch modeName {
	case "vector", "filter", "lexical", "hybrid", "hybrid+filter":
	default:
		log.Fatalf("rag-ask: неизвестный режим %q (vector, filter, lexical, hybrid или hybrid+filter)", *mode)
	}
	contextMode, err := rag.ParseContextMode(*contextModeFlag)
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	after := *topKAfter
	if after <= 0 {
		after = *topK
	}
	if after <= 0 {
		after = 5
	}

	idx, err := rag.Load(*indexPath)
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	if idx == nil {
		log.Fatalf("rag-ask: индекс не найден: %s", *indexPath)
	}
	client := llm.NewChatClient()
	var ollamaClient *llm.OllamaClient
	ctx := context.Background()
	switch providerName {
	case "openai":
		if !client.Configured() {
			log.Fatal("rag-ask: нужны LLM_BASE_URL и OPENAI_API_KEY")
		}
	case "ollama":
		if !*structured {
			log.Fatal("rag-ask: для provider=ollama нужен -structured")
		}
		if *rewriteFlag {
			log.Fatal("rag-ask: -rewrite пока не поддержан для provider=ollama; передайте уже переписанный вопрос")
		}
		ollamaClient = llm.NewOllamaClient()
		if !ollamaClient.Configured() {
			log.Fatal("rag-ask: Ollama недоступна")
		}
		if err := ollamaClient.CheckModel(ctx, *model); err != nil {
			log.Fatalf("rag-ask: %v", err)
		}
	}

	searchQuery := *question
	var rewrite *rag.Rewrite
	if *rewriteFlag {
		res, err := rag.NewRewriter(client, *model).Rewrite(ctx, *question)
		if err != nil {
			log.Fatalf("rag-ask: rewrite: %v", err)
		}
		searchQuery = res.Query
		rewrite = &res
	}

	var hits []rag.Hit
	var stats any
	switch modeName {
	case "filter":
		var filterStats rag.FilterStats
		hits, filterStats, err = rag.SearchFiltered(ctx, idx, searchQuery, *topKBefore, after, *minScore)
		stats = filterStats
	case "lexical":
		var lexicalStats rag.LexicalStats
		hits, lexicalStats, err = rag.SearchLexical(ctx, idx, searchQuery, after)
		stats = lexicalStats
	case "hybrid":
		var hybridStats rag.HybridStats
		hits, hybridStats, err = rag.SearchHybrid(ctx, idx, searchQuery, *topKBefore, after)
		stats = hybridStats
	case "hybrid+filter":
		var hybridFilterStats rag.HybridFilterStats
		hits, hybridFilterStats, err = rag.SearchHybridFiltered(ctx, idx, searchQuery, *topKBefore, after, *minScore)
		stats = hybridFilterStats
	default:
		hits, err = rag.Search(ctx, idx, searchQuery, after)
		stats = rag.FilterStats{
			Mode:       "vector",
			TopKBefore: after,
			TopKAfter:  after,
			Candidates: len(hits),
			Kept:       len(hits),
			Returned:   len(hits),
		}
	}
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}

	context := rag.ApplyContext(hits, rag.ContextOptions{
		Mode:          contextMode,
		Query:         strings.TrimSpace(*question + " " + searchQuery),
		Window:        *contextWindow,
		MaxChunkChars: *maxChunkChars,
		MaxTotalChars: *maxTotalChars,
	})
	hits = context.Hits
	out := askOutput{
		Question:    *question,
		SearchQuery: searchQuery,
		Rewrite:     rewrite,
		Pipeline:    stats,
		Provider:    providerName,
		Context: &askContext{
			Mode:          string(contextMode),
			Chunks:        len(context.Hits),
			OriginalChars: context.OriginalChars,
			ContextChars:  context.ContextChars,
			Stats:         context.Stats,
		},
	}
	if providerName == "ollama" {
		var think *bool
		if *noThink {
			v := false
			think = &v
		}
		answerer := &rag.StructuredAnswerer{
			Client:       ollamaClient,
			Model:        *model,
			MinRelevance: *minRelevance,
			NumCtx:       *numCtx,
			NumPredict:   *numPredict,
			MaxRetries:   *schemaRetries,
			Temperature:  *temperature,
			Seed:         *seed,
			Think:        think,
		}
		answer, err := answerer.AnswerHits(ctx, *question, hits)
		if err != nil {
			log.Fatalf("rag-ask: %v", err)
		}
		out.Answer = answer.Text
		out.Refused = answer.Refused
		out.Sources = answer.Sources
		out.Quotes = answer.Quotes
		out.Structured = &askStructured{
			SchemaOK:         answer.SchemaOK,
			Attempts:         answer.Attempts,
			Retries:          answer.Retries,
			NumCalls:         answer.NumCalls,
			Citations:        answer.Citations,
			PromptTokens:     answer.PromptTokens,
			CompletionTokens: answer.CompletionTokens,
			DoneReason:       answer.DoneReason,
			Error:            answer.Error,
		}
	} else {
		answerer := &rag.Answerer{Client: client, Model: *model, MinRelevance: *minRelevance}
		answer, err := answerer.AnswerHits(ctx, *question, hits)
		if err != nil {
			log.Fatalf("rag-ask: %v", err)
		}
		out.Answer = answer.Text
		out.Refused = answer.Refused
		out.Sources = answer.Sources
		out.Quotes = answer.Quotes
		out.Question = answer.Question
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	fmt.Println(string(data))
}
