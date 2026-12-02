// Command mcp-rag exposes the local RAG index to the agent.
//
// The server is designed for a persistent local MCP lifecycle: it keeps the
// JSON index in memory, so search does not reread or re-embed it on every
// call. Indexing is still an explicit operation (rag_index) because it can
// take long and should be visible in the dialogue.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	indexPath = envOr("RAG_INDEX", rag.DefaultIndexPath())
	rootDir   = envOr("RAG_ROOT", ".")

	mu      sync.Mutex
	current *rag.Index

	indexMu sync.Mutex
)

type searchArgs struct {
	Query string `json:"query" jsonschema:"поисковый запрос"`
	TopK  int    `json:"top_k,omitempty" jsonschema:"сколько фрагментов вернуть, по умолчанию 3"`
}

type searchResult struct {
	Query string    `json:"query"`
	Count int       `json:"count"`
	Hits  []rag.Hit `json:"hits"`
}

type indexArgs struct {
	Paths     []string `json:"paths,omitempty" jsonschema:"файлы или каталоги; пусто — RAG_ROOT"`
	ChunkSize int      `json:"chunk_size,omitempty" jsonschema:"размер чанка в символах, по умолчанию 1000"`
	Overlap   int      `json:"overlap,omitempty" jsonschema:"перекрытие чанков, по умолчанию 150"`
	Strategy  string   `json:"strategy,omitempty" jsonschema:"стратегия chunking: structural (заголовки/разделы) или fixed (по размеру); по умолчанию structural"`
}

type reloadResult struct {
	Reloaded bool      `json:"reloaded"`
	Stats    rag.Stats `json:"stats"`
}

func main() {
	log.SetFlags(0)
	if idx, err := rag.Load(indexPath); err == nil {
		current = idx
	} else {
		log.Printf("rag: индекс не загружен: %v", err)
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "goagent-rag",
		Version: "1.0.0",
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name: "rag_search",
		Description: "Ищет по локальному смысловому индексу RAG. " +
			"Возвращает top-k фрагментов с источником, страницей и заголовком. " +
			"Используй, когда нужен ответ по проиндексированным документам.",
	}, ragSearch)

	mcp.AddTool(server, &mcp.Tool{
		Name: "rag_index",
		Description: "Индексирует файлы или каталоги: извлекает текст, режет на чанки, " +
			"считает эмбеддинги и сохраняет JSON-индекс. Долгая операция; " +
			"вызывай, когда пользователь явно просит проиндексировать документы.",
	}, ragIndex)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "rag_stats",
		Description: "Показывает состояние локального RAG-индекса: документы, чанки, модель эмбеддингов.",
	}, ragStats)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "rag_reload",
		Description: "Перечитывает JSON-индекс с диска, например после внешней индексации.",
	}, ragReload)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatalf("mcp-rag: %v", err)
	}
}

func ragSearch(ctx context.Context, _ *mcp.CallToolRequest, args searchArgs) (*mcp.CallToolResult, searchResult, error) {
	idx, err := ensureIndex()
	if err != nil {
		return nil, searchResult{}, err
	}
	if args.TopK <= 0 {
		args.TopK = 3
	}
	hits, err := rag.Search(ctx, idx, args.Query, args.TopK)
	if err != nil {
		return nil, searchResult{}, err
	}
	hits = trimHits(hits, 600)
	return jsonContent(searchResult{Query: args.Query, Count: len(hits), Hits: hits}), searchResult{Query: args.Query, Count: len(hits), Hits: hits}, nil
}

// trimHits keeps RAG output inside the agent's prompt budget: full 1000-char
// chunks plus five hits can overflow a 10k-token prompt on their own.
func trimHits(hits []rag.Hit, maxChars int) []rag.Hit {
	if maxChars <= 0 {
		return hits
	}
	for i := range hits {
		runes := []rune(hits[i].Text)
		if len(runes) <= maxChars {
			continue
		}
		hits[i].Text = string(runes[:maxChars]) + "…"
	}
	return hits
}

func ragIndex(ctx context.Context, _ *mcp.CallToolRequest, args indexArgs) (*mcp.CallToolResult, rag.Stats, error) {
	indexMu.Lock()
	defer indexMu.Unlock()

	paths, err := safePaths(args.Paths)
	if err != nil {
		return nil, rag.Stats{}, err
	}
	embedder, err := rag.NewEmbedderFromEnv("", "", "", "")
	if err != nil {
		return nil, rag.Stats{}, err
	}
	idx, err := rag.Build(ctx, indexPath, rag.BuildOptions{
		Roots:     paths,
		ChunkSize: args.ChunkSize,
		Overlap:   args.Overlap,
		Strategy:  args.Strategy,
		Embedder:  embedder,
	})
	if err != nil {
		return nil, rag.Stats{}, err
	}

	mu.Lock()
	current = idx
	mu.Unlock()

	stats := rag.StatsOf(indexPath, idx)
	return jsonContent(stats), stats, nil
}

func ragStats(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, rag.Stats, error) {
	idx, err := ensureIndex()
	if err != nil {
		return nil, rag.Stats{}, err
	}
	stats := rag.StatsOf(indexPath, idx)
	return jsonContent(stats), stats, nil
}

func ragReload(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, reloadResult, error) {
	idx, err := rag.Load(indexPath)
	if err != nil {
		return nil, reloadResult{}, err
	}
	if idx == nil {
		return nil, reloadResult{}, fmt.Errorf("индекс не найден: %s", indexPath)
	}
	mu.Lock()
	current = idx
	mu.Unlock()
	res := reloadResult{Reloaded: true, Stats: rag.StatsOf(indexPath, idx)}
	return jsonContent(res), res, nil
}

func ensureIndex() (*rag.Index, error) {
	mu.Lock()
	idx := current
	mu.Unlock()
	if idx != nil {
		return idx, nil
	}
	idx, err := rag.Load(indexPath)
	if err != nil {
		return nil, err
	}
	if idx == nil {
		return nil, fmt.Errorf("RAG-индекс не найден: %s; сначала вызови rag_index", indexPath)
	}
	mu.Lock()
	current = idx
	mu.Unlock()
	return idx, nil
}

func safePaths(paths []string) ([]string, error) {
	root, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("RAG_ROOT: %w", err)
	}
	if len(paths) == 0 {
		return []string{root}, nil
	}
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			return nil, fmt.Errorf("путь %q: %w", raw, err)
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return nil, fmt.Errorf("путь %q: %w", raw, err)
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("путь %q вне RAG_ROOT %s", raw, root)
		}
		out = append(out, abs)
	}
	if len(out) == 0 {
		return []string{root}, nil
	}
	return out, nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func jsonContent(v any) *mcp.CallToolResult {
	body, err := json.Marshal(v)
	if err != nil {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: `{"error":"json marshal"}`}},
			IsError: true,
		}
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}
}
