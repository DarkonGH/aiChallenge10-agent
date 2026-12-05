package rag

import (
	"context"
	"fmt"
	"strings"
)

const (
	// DefaultMode is the retrieval mode used when the caller does not choose one.
	DefaultMode = "hybrid+filter"
	// DefaultHybridMinScore is calibrated for rewritten hybrid queries. It is
	// lower than DefaultMinScore because rewrite changes cosine scores.
	DefaultHybridMinScore = 0.60
)

// HybridStats describes one vector + BM25 + RRF search.
type HybridStats struct {
	Mode              string `json:"mode"`
	TopKBefore        int    `json:"top_k_before"`
	TopKAfter         int    `json:"top_k_after"`
	VectorCandidates  int    `json:"vector_candidates"`
	LexicalCandidates int    `json:"lexical_candidates"`
	Merged            int    `json:"merged"`
	Returned          int    `json:"returned"`
}

// SearchHybrid runs vector search and BM25 in parallel, then merges both
// ranked lists with reciprocal rank fusion. It does not apply min_score:
// the cosine threshold is meaningful for vector scores, not for RRF scores.
func SearchHybrid(ctx context.Context, idx *Index, query string, topBefore, topAfter int) ([]Hit, HybridStats, error) {
	if idx == nil {
		return nil, HybridStats{}, fmt.Errorf("rag: пустой индекс")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, HybridStats{}, fmt.Errorf("rag: пустой запрос")
	}
	if topBefore <= 0 {
		topBefore = DefaultTopKBefore
	}
	if topBefore > 50 {
		topBefore = 50
	}
	if topAfter <= 0 {
		topAfter = DefaultTopKAfter
	}
	if topAfter > topBefore {
		topAfter = topBefore
	}

	vectorHits, err := Search(ctx, idx, query, topBefore)
	if err != nil {
		return nil, HybridStats{}, err
	}
	lexicalHits := NewLexicalIndex(idx).Search(query, topBefore)
	merged := Fuse(vectorHits, lexicalHits, topAfter)

	return merged, HybridStats{
		Mode:              "hybrid",
		TopKBefore:        topBefore,
		TopKAfter:         topAfter,
		VectorCandidates:  len(vectorHits),
		LexicalCandidates: len(lexicalHits),
		Merged:            uniqueHitCount(vectorHits, lexicalHits),
		Returned:          len(merged),
	}, nil
}

// HybridFilterStats describes vector filter + hybrid fusion.
type HybridFilterStats struct {
	Mode              string  `json:"mode"`
	TopKBefore        int     `json:"top_k_before"`
	TopKAfter         int     `json:"top_k_after"`
	MinScore          float64 `json:"min_score"`
	VectorCandidates  int     `json:"vector_candidates"`
	VectorKept        int     `json:"vector_kept"`
	VectorDropped     int     `json:"vector_dropped"`
	LexicalCandidates int     `json:"lexical_candidates"`
	Merged            int     `json:"merged"`
	Returned          int     `json:"returned"`
}

// SearchHybridFiltered filters weak vector candidates, then merges the
// remaining vector hits with BM25 through RRF.
//
// The cosine threshold is applied to the vector branch only: RRF scores are
// rank-based and cannot be compared with cosine. Lexical hits are kept
// unfiltered so exact tokens still reach the final context.
func SearchHybridFiltered(ctx context.Context, idx *Index, query string, topBefore, topAfter int, minScore float64) ([]Hit, HybridFilterStats, error) {
	if idx == nil {
		return nil, HybridFilterStats{}, fmt.Errorf("rag: пустой индекс")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, HybridFilterStats{}, fmt.Errorf("rag: пустой запрос")
	}
	if topBefore <= 0 {
		topBefore = DefaultTopKBefore
	}
	if topBefore > 50 {
		topBefore = 50
	}
	if topAfter <= 0 {
		topAfter = DefaultTopKAfter
	}
	if topAfter > topBefore {
		topAfter = topBefore
	}

	vectorHits, err := Search(ctx, idx, query, topBefore)
	if err != nil {
		return nil, HybridFilterStats{}, err
	}
	filtered := Filter(vectorHits, minScore)
	lexicalHits := NewLexicalIndex(idx).Search(query, topBefore)
	merged := Fuse(filtered, lexicalHits, topAfter)

	return merged, HybridFilterStats{
		Mode:              "hybrid+filter",
		TopKBefore:        topBefore,
		TopKAfter:         topAfter,
		MinScore:          minScore,
		VectorCandidates:  len(vectorHits),
		VectorKept:        len(filtered),
		VectorDropped:     len(vectorHits) - len(filtered),
		LexicalCandidates: len(lexicalHits),
		Merged:            uniqueHitCount(filtered, lexicalHits),
		Returned:          len(merged),
	}, nil
}

func uniqueHitCount(lists ...[]Hit) int {
	seen := map[string]struct{}{}
	for _, hits := range lists {
		for _, hit := range hits {
			seen[fusionKey(hit)] = struct{}{}
		}
	}
	return len(seen)
}
