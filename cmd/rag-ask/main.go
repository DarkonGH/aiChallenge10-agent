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

func main() {
	log.SetFlags(0)
	indexPath := flag.String("index", rag.DefaultIndexPath(), "путь к JSON-индексу")
	question := flag.String("question", "", "вопрос по проиндексированным документам")
	topK := flag.Int("top-k", 5, "сколько чанков передать в контекст")
	model := flag.String("model", os.Getenv("LLM_MODEL"), "модель для ответа")
	flag.Parse()

	if *question == "" {
		log.Fatal("rag-ask: нужен -question")
	}
	if *model == "" {
		log.Fatal("rag-ask: нужен -model или LLM_MODEL")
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
	answerer := &rag.Answerer{Client: client, Model: *model, TopK: *topK}
	answer, err := answerer.AnswerQuestion(context.Background(), idx, *question)
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	data, err := json.MarshalIndent(answer, "", "  ")
	if err != nil {
		log.Fatalf("rag-ask: %v", err)
	}
	fmt.Println(string(data))
}
