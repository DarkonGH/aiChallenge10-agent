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
	Question    string       `json:"question"`
	SearchQuery string       `json:"search_query,omitempty"`
	Rewrite     *rag.Rewrite `json:"rewrite,omitempty"`
	Answer      string       `json:"answer"`
	Refused     bool         `json:"refused,omitempty"`
	Sources     []rag.Hit    `json:"sources"`
	Quotes      []rag.Quote  `json:"quotes"`
	Pipeline    any          `json:"pipeline"`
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
	flag.Parse()

	if *question == "" {
		log.Fatal("rag-ask: нужен -question")
	}
	if *model == "" {
		log.Fatal("rag-ask: нужен -model или LLM_MODEL")
	}

	modeName := strings.ToLower(strings.TrimSpace(*mode))
	switch modeName {
	case "vector", "filter", "lexical", "hybrid", "hybrid+filter":
	default:
		log.Fatalf("rag-ask: неизвестный режим %q (vector, filter, lexical, hybrid или hybrid+filter)", *mode)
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
	if !client.Configured() {
		log.Fatal("rag-ask: нужны LLM_BASE_URL и OPENAI_API_KEY")
	}

	ctx := context.Background()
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

	answerer := &rag.Answerer{Client: client, Model: *model, MinRelevance: *minRelevance}
	answer, err := answerer.AnswerHits(ctx, *question, hits)
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}

	data, err := json.MarshalIndent(askOutput{
		Question:    answer.Question,
		SearchQuery: searchQuery,
		Rewrite:     rewrite,
		Answer:      answer.Text,
		Refused:     answer.Refused,
		Sources:     answer.Sources,
		Quotes:      answer.Quotes,
		Pipeline:    stats,
	}, "", "  ")
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	fmt.Println(string(data))
}
