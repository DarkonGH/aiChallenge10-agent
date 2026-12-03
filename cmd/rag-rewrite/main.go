// Command rag-rewrite asks the model to rewrite control questions into search
// queries and stores the result as a deterministic cache for the rewrite bench.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
)

type question struct {
	ID       int    `json:"id"`
	Question string `json:"question"`
}

func main() {
	log.SetFlags(0)
	questionsPath := flag.String("questions", "testdata/day22-questions.json", "JSON с контрольными вопросами")
	outPath := flag.String("out", "testdata/day23-rewrites.json", "куда сохранить кэш переформулировок")
	model := flag.String("model", os.Getenv("LLM_MODEL"), "модель для rewrite")
	limit := flag.Int("limit", 0, "сколько вопросов обработать (0 — все)")
	force := flag.Bool("force", false, "перегенерировать даже при наличии кэша")
	temperature := flag.Float64("temperature", 0, "температура rewrite")
	flag.Parse()

	if *model == "" {
		log.Fatal("rag-rewrite: нужен -model или LLM_MODEL")
	}
	data, err := os.ReadFile(*questionsPath)
	if err != nil {
		log.Fatalf("rag-rewrite: %v", err)
	}
	var questions []question
	if err := json.Unmarshal(data, &questions); err != nil {
		log.Fatalf("rag-rewrite: %v", err)
	}
	if *limit > 0 && *limit < len(questions) {
		questions = questions[:*limit]
	}

	cache := map[int]rag.Rewrite{}
	if !*force {
		if old, err := os.ReadFile(*outPath); err == nil {
			var entries []rag.Rewrite
			if err := json.Unmarshal(old, &entries); err == nil {
				for _, e := range entries {
					if e.Query != "" {
						cache[e.ID] = e
					}
				}
			}
		}
	}

	client := llm.NewChatClient()
	if !client.Configured() {
		log.Fatal("rag-rewrite: нужны LLM_BASE_URL и OPENAI_API_KEY")
	}
	rewriter := rag.NewRewriter(client, *model)
	rewriter.Temperature = *temperature

	out := make([]rag.Rewrite, 0, len(questions))
	for _, q := range questions {
		if e, ok := cache[q.ID]; ok {
			out = append(out, e)
			fmt.Printf("%2d  cache  %s\n", q.ID, e.Query)
			continue
		}
		res, err := rewriter.Rewrite(context.Background(), q.Question)
		if err != nil {
			log.Fatalf("rag-rewrite: Q%d: %v", q.ID, err)
		}
		res.ID = q.ID
		out = append(out, res)
		fmt.Printf("%2d  %s\n    → %s\n", q.ID, q.Question, res.Query)
	}

	body, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		log.Fatalf("rag-rewrite: %v", err)
	}
	body = append(body, '\n')
	if err := os.WriteFile(*outPath, body, 0o644); err != nil {
		log.Fatalf("rag-rewrite: %v", err)
	}
	fmt.Printf("\nкэш: %s (%d)\n", *outPath, len(out))
}
