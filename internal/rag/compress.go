package rag

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// ContextMode is the Day28 analogue of the Week 2 context strategies:
//
//	full    — all retrieved chunks, unchanged;
//	window  — only the first N chunks (the sliding-window strategy);
//	summary — each chunk is reduced to its query-relevant sentences;
//	facts   — only query-relevant sentences are kept, under a global budget.
//
// Compression is extractive: the model sees sentences copied verbatim from the
// chunk. That keeps every citation checkable, unlike a paraphrasing summary.
type ContextMode string

const (
	ContextFull    ContextMode = "full"
	ContextWindow  ContextMode = "window"
	ContextSummary ContextMode = "summary"
	ContextFacts   ContextMode = "facts"
)

// ParseContextMode validates a mode name from a flag.
func ParseContextMode(s string) (ContextMode, error) {
	switch ContextMode(strings.ToLower(strings.TrimSpace(s))) {
	case ContextFull:
		return ContextFull, nil
	case ContextWindow:
		return ContextWindow, nil
	case ContextSummary:
		return ContextSummary, nil
	case ContextFacts:
		return ContextFacts, nil
	}
	return "", fmt.Errorf("неизвестный режим контекста %q; доступны: full, window, summary, facts", s)
}

// ContextOptions controls how retrieved chunks are placed into the prompt.
type ContextOptions struct {
	Mode          ContextMode
	Query         string
	Window        int // for window: how many top chunks to keep
	MaxChunkChars int // for summary: per-chunk budget
	MaxTotalChars int // for facts: budget for all kept sentences
}

// ChunkContextStats records what compression did to one chunk.
type ChunkContextStats struct {
	ChunkID       string `json:"chunk_id"`
	OriginalChars int    `json:"original_chars"`
	ContextChars  int    `json:"context_chars"`
	Sentences     int    `json:"sentences"`
	Kept          int    `json:"kept"`
}

// ContextResult is the prompt-ready set of hits plus diagnostics.
type ContextResult struct {
	Hits          []Hit               `json:"-"`
	Stats         []ChunkContextStats `json:"stats"`
	OriginalChars int                 `json:"original_chars"`
	ContextChars  int                 `json:"context_chars"`
}

// ApplyContext applies one context strategy to already retrieved chunks.
// Retrieval stays the same: only what reaches the model changes.
func ApplyContext(hits []Hit, opts ContextOptions) ContextResult {
	mode := opts.Mode
	if mode == "" {
		mode = ContextFull
	}
	out := ContextResult{Hits: make([]Hit, 0, len(hits))}
	for _, h := range hits {
		out.OriginalChars += len([]rune(h.Text))
	}

	switch mode {
	case ContextFull:
		out.Hits = append(out.Hits, hits...)
	case ContextWindow:
		n := opts.Window
		if n <= 0 {
			n = 3
		}
		if n > len(hits) {
			n = len(hits)
		}
		out.Hits = append(out.Hits, hits[:n]...)
	case ContextSummary:
		maxChars := opts.MaxChunkChars
		if maxChars <= 0 {
			maxChars = 600
		}
		terms := contextTerms(opts.Query)
		for _, h := range hits {
			text, sentences, kept := compressChunk(h.Text, terms, maxChars)
			nh := h
			nh.Text = text
			out.Hits = append(out.Hits, nh)
			out.Stats = append(out.Stats, ChunkContextStats{
				ChunkID:       h.ChunkID,
				OriginalChars: len([]rune(h.Text)),
				ContextChars:  len([]rune(text)),
				Sentences:     sentences,
				Kept:          kept,
			})
		}
	case ContextFacts:
		maxTotal := opts.MaxTotalChars
		if maxTotal <= 0 {
			maxTotal = 2500
		}
		terms := contextTerms(opts.Query)
		out.Hits = extractFacts(hits, terms, maxTotal, &out.Stats)
	default:
		out.Hits = append(out.Hits, hits...)
	}

	for _, h := range out.Hits {
		out.ContextChars += len([]rune(h.Text))
	}
	return out
}

// compressChunk keeps the best contiguous run of sentences for the query. A
// contiguous run matters: the model must be able to quote a span verbatim, so
// we never stitch together sentences that were separated by dropped text.
func compressChunk(text string, terms []string, maxChars int) (string, int, int) {
	sentences := splitSentences(text)
	if len(sentences) == 0 {
		return truncateContextRunes(strings.TrimSpace(text), maxChars), 0, 0
	}
	if len([]rune(text)) <= maxChars {
		return strings.TrimSpace(text), len(sentences), len(sentences)
	}

	bestStart, bestEnd, bestScore, bestChars := 0, 0, -1.0, 0
	for i := 0; i < len(sentences); i++ {
		used := 0
		score := 0.0
		for j := i; j < len(sentences); j++ {
			sentScore := contextSentenceScore(sentences[j], terms)
			if j > i && score > 0 && sentScore == 0 {
				break
			}
			n := len([]rune(sentences[j]))
			if j > i {
				n++
			}
			if used+n > maxChars {
				break
			}
			used += n
			score += sentScore
			if score > bestScore || (score == bestScore && used > bestChars) {
				bestStart, bestEnd, bestScore, bestChars = i, j+1, score, used
			}
		}
	}
	if bestEnd <= bestStart {
		// No term matched: keep the first sentences that fit.
		used := 0
		for i, sentence := range sentences {
			n := len([]rune(sentence))
			if i > 0 {
				n++
			}
			if used+n > maxChars && i > 0 {
				break
			}
			used += n
			bestEnd = i + 1
		}
	}
	parts := sentences[bestStart:bestEnd]
	return strings.Join(parts, "\n"), len(sentences), len(parts)
}

// extractFacts keeps at most two query-relevant sentences per chunk, then
// spends the global budget on the highest-scoring sentences. Chunks with no
// relevant sentence disappear entirely, so the model gets fewer, denser chunks.
func extractFacts(hits []Hit, terms []string, maxTotal int, stats *[]ChunkContextStats) []Hit {
	type candidate struct {
		hit   int
		idx   int
		text  string
		score float64
	}
	var cands []candidate
	for i, h := range hits {
		sentences := splitSentences(h.Text)
		for j, s := range sentences {
			score := contextSentenceScore(s, terms)
			if score > 0 {
				cands = append(cands, candidate{hit: i, idx: j, text: s, score: score})
			}
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score == cands[j].score {
			if cands[i].hit == cands[j].hit {
				return cands[i].idx < cands[j].idx
			}
			return cands[i].hit < cands[j].hit
		}
		return cands[i].score > cands[j].score
	})

	selected := make(map[int]map[int]bool)
	counts := make(map[int]int)
	used := 0
	for _, c := range cands {
		if counts[c.hit] >= 1 {
			continue
		}
		n := len([]rune(c.text))
		if used+n+1 > maxTotal {
			continue
		}
		if selected[c.hit] == nil {
			selected[c.hit] = make(map[int]bool)
		}
		selected[c.hit][c.idx] = true
		counts[c.hit]++
		used += n + 1
	}

	out := make([]Hit, 0, len(hits))
	for i, h := range hits {
		sentences := splitSentences(h.Text)
		idx := make([]int, 0, len(selected[i]))
		for j := range selected[i] {
			idx = append(idx, j)
		}
		sort.Ints(idx)
		parts := make([]string, 0, len(idx))
		for _, j := range idx {
			if j >= 0 && j < len(sentences) {
				parts = append(parts, sentences[j])
			}
		}
		text := strings.Join(parts, "\n")
		*stats = append(*stats, ChunkContextStats{
			ChunkID:       h.ChunkID,
			OriginalChars: len([]rune(h.Text)),
			ContextChars:  len([]rune(text)),
			Sentences:     len(sentences),
			Kept:          len(parts),
		})
		if strings.TrimSpace(text) == "" {
			continue
		}
		nh := h
		nh.Text = text
		out = append(out, nh)
	}
	return out
}

func splitSentences(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	runes := []rune(text)
	var out []string
	start := 0
	add := func(from, to int) {
		if from < 0 {
			from = 0
		}
		if to > len(runes) {
			to = len(runes)
		}
		part := strings.TrimSpace(string(runes[from:to]))
		if part != "" {
			out = append(out, part)
		}
	}
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\n' {
			add(start, i)
			start = i + 1
			continue
		}
		if !strings.ContainsRune(".!?…", runes[i]) {
			continue
		}
		// Do not split decimals like 12.6 or section numbers like "8.".
		if runes[i] == '.' && i > 0 && unicode.IsDigit(runes[i-1]) {
			continue
		}
		j := i + 1
		for j < len(runes) && strings.ContainsRune(".!?…»\"')]", runes[j]) {
			j++
		}
		if j == len(runes) || unicode.IsSpace(runes[j]) || runes[j] == '\n' {
			add(start, j)
			start = j
			i = j - 1
		}
	}
	add(start, len(runes))
	return out
}

func contextTerms(query string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, raw := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		raw = strings.ReplaceAll(raw, "ё", "е")
		if len([]rune(raw)) < 3 || stopWords[raw] || seen[raw] {
			continue
		}
		seen[raw] = true
		out = append(out, raw)
	}
	return out
}

func contextSentenceScore(sentence string, terms []string) float64 {
	low := strings.ToLower(strings.ReplaceAll(sentence, "ё", "е"))
	score := 0.0
	for _, t := range terms {
		if strings.Contains(low, t) {
			score += 1 + float64(len([]rune(t)))/10
		}
	}
	return score
}

func truncateContextRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if max <= 0 || len(r) <= max {
		return string(r)
	}
	if max <= 1 {
		return string(r[:max])
	}
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

var stopWords = map[string]bool{
	"что": true, "как": true, "для": true, "или": true, "при": true,
	"это": true, "его": true, "ее": true, "её": true, "они": true,
	"она": true, "оно": true, "все": true, "весь": true, "чем": true,
	"где": true, "когда": true, "какой": true, "какая": true, "какие": true,
	"каких": true, "почему": true, "зачем": true, "можно": true, "нужно": true,
	"быть": true, "есть": true, "был": true, "была": true, "были": true,
	"этот": true, "эта": true, "эти": true, "того": true, "также": true,
}
