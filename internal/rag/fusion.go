package rag

import "sort"

// DefaultRRFK is the usual reciprocal-rank-fusion constant. Larger values
// flatten the contribution of the first positions.
const DefaultRRFK = 60.0

// Fuse merges vector and lexical hits with equal-weight reciprocal rank fusion.
func Fuse(vector, lexical []Hit, topK int) []Hit {
	return FuseWeighted(vector, lexical, topK, 1, 1)
}

// FuseWeighted merges two ranked lists with RRF:
//
//	score(d) = wVector/(k+rankVector(d)) + wLexical/(k+rankLexical(d))
//
// A document missing from one list simply gets no contribution from it.
func FuseWeighted(vector, lexical []Hit, topK int, vectorWeight, lexicalWeight float64) []Hit {
	if topK <= 0 {
		topK = 5
	}
	if vectorWeight <= 0 {
		vectorWeight = 1
	}
	if lexicalWeight <= 0 {
		lexicalWeight = 1
	}

	type fused struct {
		hit          Hit
		score        float64
		vectorScore  float64
		lexicalScore float64
		first        int
	}
	acc := make(map[string]*fused, len(vector)+len(lexical))
	order := make([]string, 0, len(vector)+len(lexical))

	add := func(hit Hit, rank int, weight float64, vectorSide bool) {
		key := fusionKey(hit)
		f, ok := acc[key]
		if !ok {
			f = &fused{hit: hit, first: len(order)}
			acc[key] = f
			order = append(order, key)
		}
		f.score += weight / (DefaultRRFK + float64(rank))
		if vectorSide {
			if hit.Score > f.vectorScore {
				f.vectorScore = hit.Score
			}
		} else if hit.Score > f.lexicalScore {
			f.lexicalScore = hit.Score
		}
	}

	for i, hit := range vector {
		add(hit, i+1, vectorWeight, true)
	}
	for i, hit := range lexical {
		add(hit, i+1, lexicalWeight, false)
	}

	merged := make([]*fused, 0, len(order))
	for _, key := range order {
		merged = append(merged, acc[key])
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].score == merged[j].score {
			return merged[i].first < merged[j].first
		}
		return merged[i].score > merged[j].score
	})
	if len(merged) > topK {
		merged = merged[:topK]
	}

	hits := make([]Hit, 0, len(merged))
	for _, f := range merged {
		hit := f.hit
		hit.Score = f.score
		hit.VectorScore = f.vectorScore
		hit.LexicalScore = f.lexicalScore
		hits = append(hits, hit)
	}
	return hits
}

func fusionKey(hit Hit) string {
	if hit.ChunkID != "" {
		return hit.ChunkID
	}
	return hit.Doc + "\x00" + hit.Text
}
