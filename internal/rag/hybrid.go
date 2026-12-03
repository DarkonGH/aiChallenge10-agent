package rag

import (
	"context"
	"fmt"
	"strings"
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

func uniqueHitCount(lists ...[]Hit) int {
	seen := map[string]struct{}{}
	for _, hits := range lists {
		for _, hit := range hits {
			seen[fusionKey(hit)] = struct{}{}
		}
	}
	return len(seen)
}
