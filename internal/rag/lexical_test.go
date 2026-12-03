package rag

import (
	"context"
	"reflect"
	"testing"
)

func TestTokenizeKeepsIdentifiersAndVersions(t *testing.T) {
	cases := map[string][]string{
		"SearchFiltered":     {"searchfiltered"},
		"RAG_INDEX":          {"rag_index"},
		"go 1.25.0":          {"go", "1.25.0"},
		"v1.32.0":            {"v1.32.0"},
		"rag: неизвестная":   {"rag", "неизвестная"},
		"свинцово-кислотный": {"свинцово", "кислотный"},
		"top_k_before=50":    {"top_k_before", "50"},
		"2.1 В":              {"2.1", "в"},
		"ё-мкость":           {"е", "мкость"},
	}
	for input, want := range cases {
		got := tokenize(input)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("tokenize(%q) = %#v, want %#v", input, got, want)
		}
	}
}

func TestLexicalSearchExactIdentifier(t *testing.T) {
	idx := &Index{Chunks: []Chunk{
		{ChunkID: "a", Text: "func SearchFiltered(ctx context.Context) ([]Hit, FilterStats, error)", File: "internal/rag/filter.go"},
		{ChunkID: "b", Text: "func Search(ctx context.Context) ([]Hit, error)", File: "internal/rag/search.go"},
		{ChunkID: "c", Text: "BM25 ranks exact words", File: "internal/rag/lexical.go"},
	}}
	hits := NewLexicalIndex(idx).Search("SearchFiltered", 2)
	if len(hits) == 0 || hits[0].ChunkID != "a" {
		t.Fatalf("hits = %+v, want chunk a first", hits)
	}
	if hits[0].LexicalScore <= 0 {
		t.Fatalf("score = %v, want > 0", hits[0].LexicalScore)
	}
}

func TestLexicalSearchVersion(t *testing.T) {
	idx := &Index{Chunks: []Chunk{
		{ChunkID: "old", Text: "module example\n\ngo 1.24.0\n"},
		{ChunkID: "new", Text: "module example\n\ngo 1.25.0\n"},
	}}
	hits := NewLexicalIndex(idx).Search("go 1.25.0", 2)
	if len(hits) == 0 || hits[0].ChunkID != "new" {
		t.Fatalf("hits = %+v, want chunk new first", hits)
	}
}

func TestFuseRRFOrder(t *testing.T) {
	vector := []Hit{
		{ChunkID: "d1", Score: 0.9},
		{ChunkID: "d2", Score: 0.8},
	}
	lexical := []Hit{
		{ChunkID: "d2", Score: 5},
		{ChunkID: "d3", Score: 4},
	}
	got := Fuse(vector, lexical, 3)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	want := []string{"d2", "d1", "d3"}
	for i := range want {
		if got[i].ChunkID != want[i] {
			t.Fatalf("order = %v, want %v", chunkIDs(got), want)
		}
	}
	if got[0].VectorScore != 0.8 || got[0].LexicalScore != 5 {
		t.Fatalf("d2 scores = vector %v lexical %v", got[0].VectorScore, got[0].LexicalScore)
	}
}

func TestSearchHybrid(t *testing.T) {
	ctx := context.Background()
	emb := NewHashEmbedder(8)
	texts := []string{"SearchFiltered filter", "vector search", "lexical BM25"}
	vectors, err := emb.Embed(ctx, texts)
	if err != nil {
		t.Fatal(err)
	}
	idx := &Index{
		Version:  1,
		Embedder: EmbedderInfo{ID: emb.ID(), Dim: emb.Dim()},
		Chunks: []Chunk{
			{ChunkID: "a", Text: texts[0], Vector: vectors[0]},
			{ChunkID: "b", Text: texts[1], Vector: vectors[1]},
			{ChunkID: "c", Text: texts[2], Vector: vectors[2]},
		},
	}
	hits, stats, err := SearchHybrid(ctx, idx, "SearchFiltered", 10, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].ChunkID != "a" {
		t.Fatalf("hits = %+v, want chunk a first", hits)
	}
	if stats.Mode != "hybrid" || stats.VectorCandidates != 3 || stats.LexicalCandidates == 0 || stats.Returned != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func chunkIDs(hits []Hit) []string {
	out := make([]string, len(hits))
	for i := range hits {
		out[i] = hits[i].ChunkID
	}
	return out
}
