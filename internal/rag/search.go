package rag

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// Search returns the topK chunks most similar to the query.
func Search(ctx context.Context, idx *Index, query string, topK int) ([]Hit, error) {
	if idx == nil || len(idx.Chunks) == 0 {
		return nil, fmt.Errorf("rag: индекс пуст; сначала проиндексируйте документы")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("rag: пустой запрос")
	}
	if topK <= 0 {
		topK = 5
	}
	if topK > 50 {
		topK = 50
	}

	embedder, err := EmbedderForIndex(idx)
	if err != nil {
		return nil, err
	}
	vectors, err := embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("rag: embedding запроса: %w", err)
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, fmt.Errorf("rag: embedding запроса пуст")
	}
	q := vectors[0]
	if idx.Embedder.Dim > 0 && len(q) != idx.Embedder.Dim {
		return nil, fmt.Errorf("rag: размерность запроса %d не совпадает с индексом %d", len(q), idx.Embedder.Dim)
	}

	hits := make([]Hit, 0, len(idx.Chunks))
	for _, chunk := range idx.Chunks {
		if len(chunk.Vector) != len(q) {
			continue
		}
		hits = append(hits, Hit{
			Score:   Cosine(q, chunk.Vector),
			Doc:     chunk.Doc,
			File:    chunk.File,
			Source:  chunk.Source,
			Title:   chunk.Title,
			Section: chunk.Section,
			Page:    chunk.Page,
			Heading: chunk.Heading,
			ChunkID: chunkIdentity(chunk),
			Text:    chunk.Text,
		})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits, nil
}
