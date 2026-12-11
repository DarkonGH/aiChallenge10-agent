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

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	indexPath = envOr("RAG_INDEX", rag.DefaultIndexPath())
	rootDir   = envOr("RAG_ROOT", ".")

	mu         sync.Mutex
	current    *rag.Index
	activePath = indexPath

	indexMu sync.Mutex

	cfgMu        sync.RWMutex
	searchConfig = ragConfigState{
		Mode:       rag.DefaultMode,
		MinScore:   rag.DefaultHybridMinScore,
		TopKBefore: rag.DefaultTopKBefore,
		TopKAfter:  rag.DefaultTopKAfter,
	}
)

type searchArgs struct {
	Query         string  `json:"query" jsonschema:"поисковый запрос"`
	Mode          string  `json:"mode,omitempty" jsonschema:"режим: vector, filter, lexical, hybrid или hybrid+filter; по умолчанию vector"`
	TopK          int     `json:"top_k,omitempty" jsonschema:"сколько фрагментов вернуть, по умолчанию 3"`
	TopKBefore    int     `json:"top_k_before,omitempty" jsonschema:"сколько кандидатов взять до фильтра/слияния, по умолчанию 50"`
	TopKAfter     int     `json:"top_k_after,omitempty" jsonschema:"сколько фрагментов оставить после фильтра/слияния"`
	MinScore      float64 `json:"min_score,omitempty" jsonschema:"порог similarity для mode=filter и hybrid+filter, по умолчанию 0.63"`
	Rewrite       bool    `json:"rewrite,omitempty" jsonschema:"переформулировать вопрос в поисковый запрос перед поиском"`
	Index         string  `json:"index,omitempty" jsonschema:"имя индекса в каталоге RAG_INDEX; пусто — активный"`
	ContextMode   string  `json:"context_mode,omitempty" jsonschema:"сжатие перед подстановкой: full, window, summary или facts; по умолчанию full"`
	ContextWindow int     `json:"context_window,omitempty" jsonschema:"для context_mode=window: сколько первых чанков оставить, по умолчанию 3"`
	MaxChunkChars int     `json:"max_chunk_chars,omitempty" jsonschema:"для context_mode=summary: бюджет символов на чанк, по умолчанию 600"`
	MaxTotalChars int     `json:"max_total_chars,omitempty" jsonschema:"для context_mode=facts: общий бюджет символов, по умолчанию 2500"`
}

type contextInfo struct {
	Mode          string                  `json:"mode"`
	Chunks        int                     `json:"chunks"`
	OriginalChars int                     `json:"original_chars"`
	ContextChars  int                     `json:"context_chars"`
	Stats         []rag.ChunkContextStats `json:"stats,omitempty"`
}

type searchResult struct {
	Query         string       `json:"query"`
	OriginalQuery string       `json:"original_query,omitempty"`
	Rewrite       *rag.Rewrite `json:"rewrite,omitempty"`
	CitationHint  string       `json:"citation_hint,omitempty"`
	Citations     string       `json:"citations,omitempty"`
	Quotes        []rag.Quote  `json:"quotes"`
	WeakContext   bool         `json:"weak_context,omitempty"`
	Refusal       string       `json:"refusal,omitempty"`
	Count         int          `json:"count"`
	Hits          []rag.Hit    `json:"hits"`
	Pipeline      any          `json:"pipeline,omitempty"`
	Context       *contextInfo `json:"context,omitempty"`
}

// ragConfigState is the server-wide default for rag_search. Per-call arguments
// still win; this is what the user changes with rag_config.
type ragConfigState struct {
	Mode       string  `json:"mode"`
	MinScore   float64 `json:"min_score"`
	TopKBefore int     `json:"top_k_before"`
	TopKAfter  int     `json:"top_k_after"`
}

type configArgs struct {
	Mode       string  `json:"mode,omitempty" jsonschema:"режим по умолчанию: vector или filter"`
	MinScore   float64 `json:"min_score,omitempty" jsonschema:"порог similarity по умолчанию"`
	TopKBefore int     `json:"top_k_before,omitempty" jsonschema:"сколько кандидатов брать до фильтра"`
	TopKAfter  int     `json:"top_k_after,omitempty" jsonschema:"сколько чанков оставлять после фильтра"`
	Reset      bool    `json:"reset,omitempty" jsonschema:"сбросить настройки к значениям по умолчанию"`
}

type indexArgs struct {
	Paths     []string `json:"paths,omitempty" jsonschema:"файлы или каталоги; пусто — RAG_ROOT"`
	ChunkSize int      `json:"chunk_size,omitempty" jsonschema:"размер чанка в символах, по умолчанию 1000"`
	Overlap   int      `json:"overlap,omitempty" jsonschema:"перекрытие чанков, по умолчанию 150"`
	Strategy  string   `json:"strategy,omitempty" jsonschema:"стратегия chunking: structural (заголовки/разделы) или fixed (по размеру); по умолчанию structural"`
	Index     string   `json:"index,omitempty" jsonschema:"имя индекса в каталоге RAG_INDEX; пусто — активный/основной"`
}

type reloadResult struct {
	Reloaded bool      `json:"reloaded"`
	Stats    rag.Stats `json:"stats"`
}

type useArgs struct {
	Index string `json:"index" jsonschema:"имя индекса в каталоге RAG_INDEX"`
}

type listResult struct {
	Active  string      `json:"active"`
	Indexes []rag.Stats `json:"indexes"`
}

func main() {
	log.SetFlags(0)
	if idx, err := rag.Load(indexPath); err == nil {
		setCurrent(indexPath, idx)
	} else {
		log.Printf("rag: индекс не загружен: %v", err)
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "goagent-rag",
		Version: "1.0.0",
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name: "rag_search",
		Description: "Ищет по локальному индексу RAG. " +
			"Возвращает top-k фрагментов, quotes и готовый citations (Источники + Цитаты). " +
			"mode=vector — векторный поиск; mode=filter — top-50 кандидатов и отсечение по min_score; " +
			"mode=lexical — BM25 по точным словам; mode=hybrid — vector + BM25 и RRF; " +
			"mode=hybrid+filter — фильтр векторных кандидатов, затем vector + BM25 и RRF. " +
			"rewrite=true — сначала переформулировать вопрос в поисковый запрос. " +
			"Используй, когда нужен ответ по проиндексированным документам.",
	}, ragSearch)

	mcp.AddTool(server, &mcp.Tool{
		Name: "rag_config",
		Description: "Показывает или меняет настройки RAG-поиска: mode (vector/filter/lexical/hybrid), " +
			"min_score, top_k_before, top_k_after. Без аргументов возвращает текущие значения; " +
			"reset=true сбрасывает к умолчаниям.",
	}, ragConfig)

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

	mcp.AddTool(server, &mcp.Tool{
		Name:        "rag_use",
		Description: "Выбирает активный JSON-индекс из каталога RAG_INDEX по имени (без пути).",
	}, ragUse)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "rag_list",
		Description: "Показывает доступные JSON-индексы в каталоге RAG_INDEX и активный индекс.",
	}, ragList)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatalf("mcp-rag: %v", err)
	}
}

func ragSearch(ctx context.Context, _ *mcp.CallToolRequest, args searchArgs) (*mcp.CallToolResult, searchResult, error) {
	idx, err := indexFor(args.Index)
	if err != nil {
		return nil, searchResult{}, err
	}
	cfg := getSearchConfig()
	mode := strings.ToLower(strings.TrimSpace(args.Mode))
	if mode == "" {
		mode = cfg.Mode
	}
	after := args.TopKAfter
	if after <= 0 {
		after = args.TopK
	}
	before := args.TopKBefore
	switch mode {
	case "vector":
		if after <= 0 {
			after = 3
		}
		before = after
	case "filter", "hybrid", "hybrid+filter":
		if after <= 0 {
			after = cfg.TopKAfter
		}
		if before <= 0 {
			before = cfg.TopKBefore
		}
	case "lexical":
		if after <= 0 {
			after = cfg.TopKAfter
		}
		before = after
	default:
		return nil, searchResult{}, fmt.Errorf("rag_search: неизвестный режим %q (vector, filter, lexical, hybrid или hybrid+filter)", args.Mode)
	}
	if before <= 0 {
		before = rag.DefaultTopKBefore
	}
	if before > 50 {
		before = 50
	}
	if after > before {
		after = before
	}
	if after <= 0 {
		after = 3
	}

	effectiveQuery := args.Query
	var rewrite *rag.Rewrite
	if args.Rewrite {
		client := llm.NewChatClient()
		model := os.Getenv("LLM_MODEL")
		if !client.Configured() || strings.TrimSpace(model) == "" {
			return nil, searchResult{}, fmt.Errorf("rag_search: для rewrite нужны LLM_BASE_URL, OPENAI_API_KEY и LLM_MODEL")
		}
		res, err := rag.NewRewriter(client, model).Rewrite(ctx, args.Query)
		if err != nil {
			return nil, searchResult{}, fmt.Errorf("rag_search: rewrite: %w", err)
		}
		effectiveQuery = res.Query
		rewrite = &res
	}

	var hits []rag.Hit
	var stats any
	switch mode {
	case "vector":
		hits, err = rag.Search(ctx, idx, effectiveQuery, after)
		stats = rag.FilterStats{
			Mode:       "vector",
			TopKBefore: after,
			TopKAfter:  after,
			Candidates: len(hits),
			Kept:       len(hits),
			Returned:   len(hits),
		}
	case "filter":
		minScore := args.MinScore
		if minScore <= 0 {
			minScore = cfg.MinScore
		}
		var filterStats rag.FilterStats
		hits, filterStats, err = rag.SearchFiltered(ctx, idx, effectiveQuery, before, after, minScore)
		stats = filterStats
	case "lexical":
		var lexicalStats rag.LexicalStats
		hits, lexicalStats, err = rag.SearchLexical(ctx, idx, effectiveQuery, after)
		stats = lexicalStats
	case "hybrid":
		var hybridStats rag.HybridStats
		hits, hybridStats, err = rag.SearchHybrid(ctx, idx, effectiveQuery, before, after)
		stats = hybridStats
	case "hybrid+filter":
		minScore := args.MinScore
		if minScore <= 0 {
			minScore = cfg.MinScore
		}
		var hybridFilterStats rag.HybridFilterStats
		hits, hybridFilterStats, err = rag.SearchHybridFiltered(ctx, idx, effectiveQuery, before, after, minScore)
		stats = hybridFilterStats
	}
	if err != nil {
		return nil, searchResult{}, err
	}

	contextMode := rag.ContextFull
	if strings.TrimSpace(args.ContextMode) != "" {
		contextMode, err = rag.ParseContextMode(args.ContextMode)
		if err != nil {
			return nil, searchResult{}, fmt.Errorf("rag_search: %w", err)
		}
	}
	contextResult := rag.ApplyContext(hits, rag.ContextOptions{
		Mode:          contextMode,
		Query:         effectiveQuery,
		Window:        args.ContextWindow,
		MaxChunkChars: args.MaxChunkChars,
		MaxTotalChars: args.MaxTotalChars,
	})
	hits = contextResult.Hits

	quotes := rag.BuildQuotes(effectiveQuery, hits, 0)
	relevanceMin := cfg.MinScore
	if args.MinScore > 0 {
		relevanceMin = args.MinScore
	}
	weak := rag.WeakContext(hits, relevanceMin)
	hint := "В финальном ответе после каждого факта ставь [1], [2] подряд без пропусков — номера из citations; список источников не дублируй."
	if weak {
		hint = "Контекст слабый: ответь ровно «Не знаю. Уточните вопрос.» и не добавляй источники."
		// A refusal must not carry a citation block: there is no supported
		// answer to cite.
		quotes = nil
	}
	res := searchResult{
		Query:        effectiveQuery,
		Rewrite:      rewrite,
		CitationHint: hint,
		Count:        len(hits),
		Hits:         trimHits(hits, 600),
		Quotes:       quotes,
		Citations:    rag.FormatCitations(hits, quotes),
		WeakContext:  weak,
		Pipeline:     stats,
		Context: &contextInfo{
			Mode:          string(contextMode),
			Chunks:        len(hits),
			OriginalChars: contextResult.OriginalChars,
			ContextChars:  contextResult.ContextChars,
			Stats:         contextResult.Stats,
		},
	}
	if weak {
		res.Refusal = rag.RefusalText
		res.Citations = ""
	}
	if rewrite != nil {
		res.OriginalQuery = args.Query
	}
	return jsonContent(res), res, nil
}

func getSearchConfig() ragConfigState {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return searchConfig
}

func setSearchConfig(cfg ragConfigState) {
	cfgMu.Lock()
	searchConfig = cfg
	cfgMu.Unlock()
}

func ragConfig(_ context.Context, _ *mcp.CallToolRequest, args configArgs) (*mcp.CallToolResult, ragConfigState, error) {
	cfg := getSearchConfig()
	if args.Reset {
		cfg = ragConfigState{
			Mode:       rag.DefaultMode,
			MinScore:   rag.DefaultHybridMinScore,
			TopKBefore: rag.DefaultTopKBefore,
			TopKAfter:  rag.DefaultTopKAfter,
		}
	}
	if mode := strings.ToLower(strings.TrimSpace(args.Mode)); mode != "" {
		cfg.Mode = mode
	}
	if args.MinScore > 0 {
		cfg.MinScore = args.MinScore
	}
	if args.TopKBefore > 0 {
		cfg.TopKBefore = args.TopKBefore
	}
	if args.TopKAfter > 0 {
		cfg.TopKAfter = args.TopKAfter
	}
	if err := cfg.validate(); err != nil {
		return nil, ragConfigState{}, err
	}
	setSearchConfig(cfg)
	return jsonContent(cfg), cfg, nil
}

func (c ragConfigState) validate() error {
	switch c.Mode {
	case "vector", "filter", "lexical", "hybrid", "hybrid+filter":
	default:
		return fmt.Errorf("rag_config: mode должен быть vector, filter, lexical, hybrid или hybrid+filter, получено %q", c.Mode)
	}
	if c.MinScore <= 0 || c.MinScore > 1 {
		return fmt.Errorf("rag_config: min_score должен быть в (0, 1], получено %v", c.MinScore)
	}
	if c.TopKBefore <= 0 || c.TopKBefore > 50 {
		return fmt.Errorf("rag_config: top_k_before должен быть в [1, 50], получено %d", c.TopKBefore)
	}
	if c.TopKAfter <= 0 || c.TopKAfter > c.TopKBefore {
		return fmt.Errorf("rag_config: top_k_after должен быть в [1, top_k_before], получено %d при before=%d", c.TopKAfter, c.TopKBefore)
	}
	return nil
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

	target, err := indexPathFor(args.Index)
	if err != nil {
		return nil, rag.Stats{}, err
	}
	paths, err := safePaths(args.Paths)
	if err != nil {
		return nil, rag.Stats{}, err
	}
	embedder, err := rag.NewEmbedderFromEnv("", "", "", "")
	if err != nil {
		return nil, rag.Stats{}, err
	}
	idx, err := rag.Build(ctx, target, rag.BuildOptions{
		Roots:     paths,
		ChunkSize: args.ChunkSize,
		Overlap:   args.Overlap,
		Strategy:  args.Strategy,
		Embedder:  embedder,
	})
	if err != nil {
		return nil, rag.Stats{}, err
	}

	setCurrent(target, idx)
	stats := rag.StatsOf(target, idx)
	return jsonContent(stats), stats, nil
}

func ragStats(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, rag.Stats, error) {
	idx, err := ensureIndex()
	if err != nil {
		return nil, rag.Stats{}, err
	}
	stats := rag.StatsOf(currentPath(), idx)
	return jsonContent(stats), stats, nil
}

func ragReload(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, reloadResult, error) {
	path := currentPath()
	idx, err := rag.Load(path)
	if err != nil {
		return nil, reloadResult{}, err
	}
	if idx == nil {
		return nil, reloadResult{}, fmt.Errorf("индекс не найден: %s", path)
	}
	setCurrent(path, idx)
	res := reloadResult{Reloaded: true, Stats: rag.StatsOf(path, idx)}
	return jsonContent(res), res, nil
}

func ensureIndex() (*rag.Index, error) {
	mu.Lock()
	idx := current
	mu.Unlock()
	if idx != nil {
		return idx, nil
	}
	path := currentPath()
	idx, err := rag.Load(path)
	if err != nil {
		return nil, err
	}
	if idx == nil {
		return nil, fmt.Errorf("RAG-индекс не найден: %s; сначала вызови rag_index", path)
	}
	setCurrent(path, idx)
	return idx, nil
}

func currentPath() string {
	mu.Lock()
	defer mu.Unlock()
	return activePath
}

func setCurrent(path string, idx *rag.Index) {
	mu.Lock()
	activePath = path
	current = idx
	mu.Unlock()
}

func indexPathFor(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return currentPath(), nil
	}
	if filepath.Base(name) != name {
		return "", fmt.Errorf("имя индекса должно быть без каталогов: %q", name)
	}
	if !strings.HasSuffix(strings.ToLower(name), ".json") {
		name += ".json"
	}
	return filepath.Join(filepath.Dir(indexPath), name), nil
}

func indexFor(name string) (*rag.Index, error) {
	if strings.TrimSpace(name) == "" {
		return ensureIndex()
	}
	path, err := indexPathFor(name)
	if err != nil {
		return nil, err
	}
	idx, err := rag.Load(path)
	if err != nil {
		return nil, err
	}
	if idx == nil {
		return nil, fmt.Errorf("RAG-индекс не найден: %s", path)
	}
	return idx, nil
}

func ragUse(_ context.Context, _ *mcp.CallToolRequest, args useArgs) (*mcp.CallToolResult, reloadResult, error) {
	path, err := indexPathFor(args.Index)
	if err != nil {
		return nil, reloadResult{}, err
	}
	idx, err := rag.Load(path)
	if err != nil {
		return nil, reloadResult{}, err
	}
	if idx == nil {
		return nil, reloadResult{}, fmt.Errorf("RAG-индекс не найден: %s", path)
	}
	setCurrent(path, idx)
	res := reloadResult{Reloaded: true, Stats: rag.StatsOf(path, idx)}
	return jsonContent(res), res, nil
}

func ragList(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listResult, error) {
	dir := filepath.Dir(indexPath)
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, listResult{}, err
	}
	res := listResult{Active: currentPath()}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		idx, err := rag.Load(path)
		if err != nil || idx == nil {
			continue
		}
		res.Indexes = append(res.Indexes, rag.StatsOf(path, idx))
	}
	return jsonContent(res), res, nil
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
