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

type question struct {
	ID       int      `json:"id"`
	Question string   `json:"question"`
	Expected []string `json:"expected"`
	Source   string   `json:"source"`
	Section  string   `json:"section"`
}

type result struct {
	ID           int      `json:"id"`
	Question     string   `json:"question"`
	Expected     []string `json:"expected"`
	Source       string   `json:"source"`
	Section      string   `json:"section"`
	RAGAnswer    string   `json:"rag_answer,omitempty"`
	NoRAGAnswer  string   `json:"no_rag_answer,omitempty"`
	RAGError     string   `json:"rag_error,omitempty"`
	NoRAGError   string   `json:"no_rag_error,omitempty"`
	RAGCorrect   bool     `json:"rag_correct"`
	NoRAGCorrect bool     `json:"no_rag_correct"`
	RetrievalHit bool     `json:"retrieval_hit"`
	Hits         []hitRef `json:"hits,omitempty"`
}

type hitRef struct {
	Doc     string  `json:"doc"`
	Section string  `json:"section"`
	Score   float64 `json:"score"`
	Text    string  `json:"-"`
}

func main() {
	log.SetFlags(0)
	questionsPath := flag.String("questions", "testdata/day22-questions.json", "JSON с контрольными вопросами")
	indexPath := flag.String("index", rag.DefaultIndexPath(), "путь к RAG-индексу")
	model := flag.String("model", os.Getenv("LLM_MODEL"), "модель для RAG и no-RAG")
	topK := flag.Int("top-k", 5, "сколько чанков передать в RAG")
	outPath := flag.String("out", "/tmp/rag-eval.json", "куда сохранить отчёт")
	flag.Parse()

	if *model == "" {
		log.Fatal("rag-eval: нужен -model или LLM_MODEL")
	}
	data, err := os.ReadFile(*questionsPath)
	if err != nil {
		log.Fatalf("rag-eval: %v", err)
	}
	var questions []question
	if err := json.Unmarshal(data, &questions); err != nil {
		log.Fatalf("rag-eval: %v", err)
	}
	idx, err := rag.Load(*indexPath)
	if err != nil {
		log.Fatalf("rag-eval: %v", err)
	}
	if idx == nil {
		log.Fatalf("rag-eval: индекс не найден: %s", *indexPath)
	}
	client := llm.NewChatClient()
	if !client.Configured() {
		log.Fatal("rag-eval: нужны LLM_BASE_URL и OPENAI_API_KEY")
	}
	answerer := &rag.Answerer{Client: client, Model: *model, TopK: *topK}

	results := make([]result, 0, len(questions))
	ragOK, noRAGOK, hitOK, searchMiss, generationMiss := 0, 0, 0, 0, 0
	for _, q := range questions {
		r := result{ID: q.ID, Question: q.Question, Expected: q.Expected, Source: q.Source, Section: q.Section}
		answer, err := answerer.AnswerQuestion(context.Background(), idx, q.Question)
		if err != nil {
			r.RAGError = err.Error()
		} else {
			r.RAGAnswer = answer.Text
			for _, h := range answer.Sources {
				r.Hits = append(r.Hits, hitRef{Doc: h.Doc, Section: h.Section, Score: h.Score, Text: h.Text})
			}
		}
		resp, err := client.Chat(context.Background(), *model, []llm.Message{
			{Role: "system", Content: "Отвечай кратко и по существу. Если не знаешь — скажи, что не знаешь."},
			{Role: "user", Content: q.Question},
		}, nil, 0.2)
		if err != nil {
			r.NoRAGError = err.Error()
		} else {
			r.NoRAGAnswer = strings.TrimSpace(resp.Content)
		}
		r.RAGCorrect = containsAll(r.RAGAnswer, q.Expected)
		r.NoRAGCorrect = containsAll(r.NoRAGAnswer, q.Expected)
		r.RetrievalHit = retrieved(r.Hits, q)
		if r.RAGCorrect {
			ragOK++
		}
		if r.NoRAGCorrect {
			noRAGOK++
		}
		if r.RetrievalHit {
			hitOK++
		} else {
			searchMiss++
		}
		if r.RetrievalHit && !r.RAGCorrect {
			generationMiss++
		}
		results = append(results, r)
		fmt.Printf("%2d  RAG=%v  noRAG=%v  hit=%v  %s\n", q.ID, r.RAGCorrect, r.NoRAGCorrect, r.RetrievalHit, q.Question)
	}

	summary := map[string]any{
		"questions":       len(questions),
		"rag_correct":     ragOK,
		"no_rag_correct":  noRAGOK,
		"retrieval_hits":  hitOK,
		"search_miss":     searchMiss,
		"generation_miss": generationMiss,
		"results":         results,
	}
	body, _ := json.MarshalIndent(summary, "", "  ")
	if err := os.WriteFile(*outPath, body, 0o644); err != nil {
		log.Fatalf("rag-eval: %v", err)
	}
	fmt.Printf("\nRAG %d/%d · no-RAG %d/%d · retrieval %d/%d · search-miss %d · generation-miss %d\n",
		ragOK, len(questions), noRAGOK, len(questions), hitOK, len(questions), searchMiss, generationMiss)
	fmt.Printf("отчёт: %s\n", *outPath)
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

func retrieved(hits []hitRef, q question) bool {
	if len(hits) == 0 {
		return false
	}
	for _, h := range hits {
		if containsAll(h.Text, q.Expected) {
			return true
		}
		if strings.Contains(normalize(h.Section), normalize(q.Section)) {
			return true
		}
	}
	return false
}
