package rag

import "context"

const (
	// DefaultMinScore is the calibrated cosine cutoff for the relevance filter.
	DefaultMinScore = 0.63
	// DefaultTopKBefore is how many vector candidates the filter sees.
	DefaultTopKBefore = 50
	// DefaultTopKAfter is how many chunks survive into the LLM context.
	DefaultTopKAfter = 5
)

// Filter drops chunks whose similarity is below minScore.
//
// It is a relevance filter, not a reranker: the order of the remaining chunks
// is preserved. A non-positive threshold disables filtering.
func Filter(hits []Hit, minScore float64) []Hit {
	if minScore <= 0 {
		return append([]Hit(nil), hits...)
	}
	out := make([]Hit, 0, len(hits))
	for _, hit := range hits {
		if hit.Score >= minScore {
			out = append(out, hit)
		}
	}
	return out
}

// FilterStats describes what happened between the first-stage search and the
// context passed to the LLM.
type FilterStats struct {
	Mode       string  `json:"mode"`
	TopKBefore int     `json:"top_k_before"`
	TopKAfter  int     `json:"top_k_after"`
	MinScore   float64 `json:"min_score,omitempty"`
	Candidates int     `json:"candidates"`
	Kept       int     `json:"kept"`
	Returned   int     `json:"returned"`
	Dropped    int     `json:"dropped"`
}

// SearchFiltered runs vector search, applies a similarity threshold and limits
// the result to topAfter chunks.
func SearchFiltered(ctx context.Context, idx *Index, query string, topBefore, topAfter int, minScore float64) ([]Hit, FilterStats, error) {
	if topBefore <= 0 {
		topBefore = DefaultTopKBefore
	}
	if topAfter <= 0 {
		topAfter = 5
	}
	if topAfter > topBefore {
		topAfter = topBefore
	}

	hits, err := Search(ctx, idx, query, topBefore)
	if err != nil {
		return nil, FilterStats{}, err
	}
	stats := FilterStats{
		Mode:       "filter",
		TopKBefore: topBefore,
		TopKAfter:  topAfter,
		MinScore:   minScore,
		Candidates: len(hits),
	}
	filtered := Filter(hits, minScore)
	stats.Kept = len(filtered)
	if len(filtered) > topAfter {
		filtered = filtered[:topAfter]
	}
	stats.Returned = len(filtered)
	stats.Dropped = stats.Candidates - stats.Kept
	return filtered, stats, nil
}
