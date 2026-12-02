package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
)

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }

func (m *multiFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

func main() {
	log.SetFlags(0)

	var roots multiFlag
	flag.Var(&roots, "root", "файл или каталог для индексации; можно повторять")
	out := flag.String("out", rag.DefaultIndexPath(), "путь к JSON-индексу")
	chunkSize := flag.Int("chunk-size", 1000, "размер чанка в символах")
	overlap := flag.Int("overlap", 150, "перекрытие чанков в символах")
	strategy := flag.String("strategy", "structural", "стратегия chunking: structural или fixed")
	provider := flag.String("provider", "", "embedding provider: openai или hash")
	model := flag.String("model", "", "модель эмбеддингов")
	baseURL := flag.String("base-url", "", "OpenAI-совместимый base URL")
	apiKey := flag.String("api-key", "", "API key для эмбеддингов")
	flag.Parse()

	if len(roots) == 0 {
		roots = append(roots, ".")
	}
	embedder, err := rag.NewEmbedderFromEnv(*provider, *model, *baseURL, *apiKey)
	if err != nil {
		log.Fatalf("rag-index: %v", err)
	}

	idx, err := rag.Build(context.Background(), *out, rag.BuildOptions{
		Roots:     roots,
		ChunkSize: *chunkSize,
		Overlap:   *overlap,
		Strategy:  *strategy,
		Embedder:  embedder,
	})
	if err != nil {
		log.Fatalf("rag-index: %v", err)
	}

	stats := rag.StatsOf(*out, idx)
	body, _ := json.MarshalIndent(stats, "", "  ")
	fmt.Println(string(body))
	_ = os.Stdout.Sync()
}
