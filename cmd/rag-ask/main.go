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
	Question string          `json:"question"`
	Answer   string          `json:"answer"`
	Sources  []rag.Hit       `json:"sources"`
	Pipeline rag.FilterStats `json:"pipeline"`
}

func main() {
	log.SetFlags(0)
	indexPath := flag.String("index", rag.DefaultIndexPath(), "путь к JSON-индексу")
	question := flag.String("question", "", "вопрос по проиндексированным документам")
	mode := flag.String("mode", "vector", "режим поиска: vector или filter")
	topK := flag.Int("top-k", rag.DefaultTopKAfter, "сколько чанков передать в контекст (алиас top-k-after)")
	topKAfter := flag.Int("top-k-after", 0, "сколько чанков оставить после фильтра")
	topKBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов взять до фильтра")
	minScore := flag.Float64("min-score", rag.DefaultMinScore, "порог similarity для mode=filter")
	model := flag.String("model", os.Getenv("LLM_MODEL"), "модель для ответа")
	flag.Parse()

	if *question == "" {
		log.Fatal("rag-ask: нужен -question")
	}
	if *model == "" {
		log.Fatal("rag-ask: нужен -model или LLM_MODEL")
	}

	modeName := strings.ToLower(strings.TrimSpace(*mode))
	if modeName != "vector" && modeName != "filter" {
		log.Fatalf("rag-ask: неизвестный режим %q (vector или filter)", *mode)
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
	var hits []rag.Hit
	var stats rag.FilterStats
	switch modeName {
	case "filter":
		hits, stats, err = rag.SearchFiltered(ctx, idx, *question, *topKBefore, after, *minScore)
	default:
		hits, err = rag.Search(ctx, idx, *question, after)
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

	answerer := &rag.Answerer{Client: client, Model: *model}
	answer, err := answerer.AnswerHits(ctx, *question, hits)
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}

	data, err := json.MarshalIndent(askOutput{
		Question: answer.Question,
		Answer:   answer.Text,
		Sources:  answer.Sources,
		Pipeline: stats,
	}, "", "  ")
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	fmt.Println(string(data))
}
