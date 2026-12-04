package rag

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// LexicalIndex is an in-memory BM25 index over the chunks of one RAG index.
// It is cheap to build (a few hundred chunks) and is rebuilt per query.
type LexicalIndex struct {
	chunks   []Chunk
	postings map[string][]posting
	docLen   []int
	avgdl    float64
}

type posting struct {
	doc int
	tf  int
}

// LexicalStats describes one lexical search.
type LexicalStats struct {
	Mode       string `json:"mode"`
	TopK       int    `json:"top_k"`
	Candidates int    `json:"candidates"`
	Returned   int    `json:"returned"`
}

// NewLexicalIndex builds BM25 statistics for idx.
func NewLexicalIndex(idx *Index) *LexicalIndex {
	l := &LexicalIndex{postings: map[string][]posting{}}
	if idx == nil || len(idx.Chunks) == 0 {
		return l
	}
	l.chunks = idx.Chunks
	l.docLen = make([]int, len(idx.Chunks))
	total := 0
	for i := range idx.Chunks {
		text := idx.Chunks[i].Text + "\n" + idx.Chunks[i].File + "\n" + idx.Chunks[i].Section + "\n" + idx.Chunks[i].Heading
		tokens := tokenize(text)
		l.docLen[i] = len(tokens)
		total += len(tokens)
		if len(tokens) == 0 {
			continue
		}
		tf := make(map[string]int, len(tokens))
		for _, token := range tokens {
			tf[token]++
		}
		for token, count := range tf {
			l.postings[token] = append(l.postings[token], posting{doc: i, tf: count})
		}
	}
	if len(idx.Chunks) > 0 {
		l.avgdl = float64(total) / float64(len(idx.Chunks))
	}
	if l.avgdl <= 0 {
		l.avgdl = 1
	}
	return l
}

// Search returns up to topK chunks ranked by BM25.
func (l *LexicalIndex) Search(query string, topK int) []Hit {
	if l == nil || len(l.chunks) == 0 {
		return nil
	}
	if topK <= 0 {
		topK = 5
	}
	if topK > 50 {
		topK = 50
	}

	terms := uniqueTokens(tokenize(query))
	if len(terms) == 0 {
		return nil
	}

	n := len(l.chunks)
	scores := make([]float64, n)
	matched := make([]bool, n)
	for _, term := range terms {
		postings := l.postings[term]
		df := len(postings)
		if df == 0 {
			continue
		}
		idf := math.Log(1 + (float64(n-df)+0.5)/(float64(df)+0.5))
		for _, p := range postings {
			dl := float64(l.docLen[p.doc])
			denom := float64(p.tf) + bm25K1*(1-bm25B+bm25B*dl/l.avgdl)
			if denom <= 0 {
				continue
			}
			scores[p.doc] += idf * (float64(p.tf) * (bm25K1 + 1)) / denom
			matched[p.doc] = true
		}
	}

	order := make([]int, 0)
	for i := range scores {
		if matched[i] && scores[i] > 0 {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		if scores[order[i]] == scores[order[j]] {
			return order[i] < order[j]
		}
		return scores[order[i]] > scores[order[j]]
	})

	if len(order) > topK {
		order = order[:topK]
	}
	hits := make([]Hit, 0, len(order))
	for _, i := range order {
		hit := hitFromChunk(l.chunks[i], scores[i])
		hit.LexicalScore = scores[i]
		hits = append(hits, hit)
	}
	return hits
}

// SearchLexical is a convenience wrapper that builds the BM25 index and
// searches it. It does not call the embedding model.
func SearchLexical(_ context.Context, idx *Index, query string, topK int) ([]Hit, LexicalStats, error) {
	if idx == nil {
		return nil, LexicalStats{}, fmt.Errorf("rag: пустой индекс")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, LexicalStats{}, fmt.Errorf("rag: пустой запрос")
	}
	if topK <= 0 {
		topK = 5
	}
	if topK > 50 {
		topK = 50
	}
	lex := NewLexicalIndex(idx)
	hits := lex.Search(query, topK)
	return hits, LexicalStats{
		Mode:       "lexical",
		TopK:       topK,
		Candidates: len(idx.Chunks),
		Returned:   len(hits),
	}, nil
}

func hitFromChunk(chunk Chunk, score float64) Hit {
	return Hit{
		Score:   score,
		Doc:     chunk.Doc,
		File:    chunk.File,
		Source:  chunk.Source,
		Title:   chunk.Title,
		Section: chunk.Section,
		Page:    chunk.Page,
		Heading: chunk.Heading,
		ChunkID: chunkIdentity(chunk),
		Text:    chunk.Text,
	}
}

func uniqueTokens(tokens []string) []string {
	seen := make(map[string]struct{}, len(tokens))
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		out = append(out, token)
	}
	return out
}

// tokenize lowercases text, normalizes ё and keeps identifiers and versions
// together: rag_search stays one token, 1.25.0 and v1.32.0 stay one token.
func tokenize(text string) []string {
	text = strings.ToLower(strings.ReplaceAll(text, "ё", "е"))
	runes := []rune(text)
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for i, r := range runes {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
			current.WriteRune(r)
		case r == '.' && i > 0 && i+1 < len(runes) &&
			unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1]):
			current.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	return tokens
}
