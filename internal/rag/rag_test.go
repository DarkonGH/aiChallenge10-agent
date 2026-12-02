package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChunkTextRespectsSize(t *testing.T) {
	text := strings.Repeat("alpha beta gamma delta. ", 120)
	chunks := ChunkText(text, 200, 40)
	if len(chunks) < 2 {
		t.Fatalf("ожидалось несколько чанков, получено %d", len(chunks))
	}
	for i, chunk := range chunks {
		if n := utf8.RuneCountInString(chunk); n > 240 {
			t.Fatalf("чанк %d слишком длинный: %d рун", i, n)
		}
		if strings.TrimSpace(chunk) == "" {
			t.Fatalf("чанк %d пустой", i)
		}
	}
}

func TestChunkDocumentIDsAndPages(t *testing.T) {
	pages := []Page{{Number: 1, Text: "# Intro\nfirst page"}, {Number: 2, Text: "second page"}}
	chunks := ChunkDocument("docs/a.md", "abc123", pages, 1000, 150)
	if len(chunks) != 2 {
		t.Fatalf("ожидалось 2 чанка, получено %d", len(chunks))
	}
	if chunks[0].ID != "abc123:0000" || chunks[1].ID != "abc123:0001" {
		t.Fatalf("неверные ID: %q, %q", chunks[0].ID, chunks[1].ID)
	}
	if chunks[0].Page != 1 || chunks[1].Page != 2 {
		t.Fatalf("неверные страницы: %d, %d", chunks[0].Page, chunks[1].Page)
	}
}

func TestHashEmbedderAndSearch(t *testing.T) {
	emb := NewHashEmbedder(64)
	index := &Index{
		Version:  1,
		Embedder: EmbedderInfo{ID: emb.ID(), Dim: 64},
		Chunks: []Chunk{
			{ID: "a", Doc: "mcp.md", Text: "MCP orchestration and routing"},
			{ID: "b", Doc: "forex.md", Text: "forex rates and currency summary"},
		},
	}
	vectors, err := emb.Embed(context.Background(), []string{index.Chunks[0].Text, index.Chunks[1].Text})
	if err != nil {
		t.Fatal(err)
	}
	index.Chunks[0].Vector, index.Chunks[1].Vector = vectors[0], vectors[1]
	hits, err := Search(context.Background(), index, "forex", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Doc != "forex.md" {
		t.Fatalf("неожиданный top hit: %+v", hits)
	}
}

func TestStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rag", "index.json")
	index := &Index{
		Version:  1,
		Embedder: EmbedderInfo{ID: "hash:64", Dim: 64},
		Chunks:   []Chunk{{ID: "a", Doc: "a.md", Text: "hello", Vector: []float32{1, 0}}},
	}
	if err := Save(path, index); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got.Chunks) != 1 || got.Chunks[0].ID != "a" {
		t.Fatalf("неверный индекс после Load: %+v", got)
	}
}

func TestBuildTextFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.md"), []byte("# MCP\nMCP routing and tools"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.md"), []byte("# Forex\nUSD/RUB rates"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "index.json")
	index, err := Build(context.Background(), out, BuildOptions{
		Roots:     []string{root},
		ChunkSize: 1000,
		Overlap:   150,
		Embedder:  NewHashEmbedder(64),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Documents) != 2 || len(index.Chunks) == 0 {
		t.Fatalf("неверный индекс: documents=%d chunks=%d", len(index.Documents), len(index.Chunks))
	}
	if index.Embedder.Dim != 64 {
		t.Fatalf("неверная размерность: %d", index.Embedder.Dim)
	}
}
