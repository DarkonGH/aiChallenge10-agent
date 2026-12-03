package rag

import (
	"context"
	"testing"
)

func TestFilterKeepsOrderAndDropsBelowThreshold(t *testing.T) {
	hits := []Hit{
		{ChunkID: "a", Score: 0.9},
		{ChunkID: "b", Score: 0.5},
		{ChunkID: "c", Score: 0.49},
	}
	got := Filter(hits, 0.5)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].ChunkID != "a" || got[1].ChunkID != "b" {
		t.Fatalf("order changed: %+v", got)
	}
	if hits[2].ChunkID != "c" {
		t.Fatal("Filter mutated the input")
	}
}

func TestFilterDisabledReturnsCopy(t *testing.T) {
	hits := []Hit{{ChunkID: "a", Score: 0.1}}
	got := Filter(hits, 0)
	if len(got) != 1 || got[0].ChunkID != "a" {
		t.Fatalf("unexpected result: %+v", got)
	}
	got[0].ChunkID = "changed"
	if hits[0].ChunkID != "a" {
		t.Fatal("Filter returned the original slice")
	}
}

func TestSearchFiltered(t *testing.T) {
	ctx := context.Background()
	emb := NewHashEmbedder(8)
	vectors, err := emb.Embed(ctx, []string{"alpha", "beta"})
	if err != nil {
		t.Fatal(err)
	}
	idx := &Index{
		Version:  1,
		Embedder: EmbedderInfo{ID: emb.ID(), Dim: emb.Dim()},
		Chunks: []Chunk{
			{ID: "alpha", Text: "alpha", Vector: vectors[0]},
			{ID: "beta", Text: "beta", Vector: vectors[1]},
		},
	}

	hits, stats, err := SearchFiltered(ctx, idx, "alpha", 5, 1, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ChunkID != "alpha" {
		t.Fatalf("hits = %+v, want alpha", hits)
	}
	if stats.Candidates != 2 || stats.Kept != 1 || stats.Returned != 1 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}
