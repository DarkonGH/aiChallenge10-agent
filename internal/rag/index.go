package rag

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// Build extracts, chunks and embeds all files, then saves the JSON index.
func Build(ctx context.Context, out string, opts BuildOptions) (*Index, error) {
	size := opts.ChunkSize
	if size <= 0 {
		size = 1000
	}
	overlap := opts.Overlap
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		return nil, fmt.Errorf("rag: overlap (%d) должен быть меньше chunk_size (%d)", overlap, size)
	}
	if len(opts.Roots) == 0 {
		return nil, fmt.Errorf("rag: не заданы файлы или каталоги")
	}

	files, err := CollectFiles(opts.Roots)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("rag: не найдено текстовых файлов")
	}

	embedder := opts.Embedder
	if embedder == nil {
		embedder, err = NewEmbedderFromEnv("", "", "", "")
		if err != nil {
			return nil, err
		}
	}

	outAbs, _ := filepath.Abs(out)
	var documents []Document
	var chunks []Chunk
	var texts []string
	for _, file := range files {
		abs, _ := filepath.Abs(file)
		if outAbs != "" && abs == outAbs {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("rag: %s: %w", file, err)
		}
		pages, err := Extract(file)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		docID := hex.EncodeToString(sum[:])[:16]
		docChunks := ChunkDocument(filepath.ToSlash(file), docID, pages, size, overlap)
		if len(docChunks) == 0 {
			continue
		}
		documents = append(documents, Document{
			Path:   filepath.ToSlash(file),
			SHA256: hex.EncodeToString(sum[:]),
			Pages:  len(pages),
			Chunks: len(docChunks),
		})
		for _, chunk := range docChunks {
			chunks = append(chunks, chunk)
			texts = append(texts, chunk.Text)
		}
	}
	if len(chunks) == 0 {
		return nil, fmt.Errorf("rag: не найдено текста для индексации")
	}

	vectors, err := embedder.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("rag: embeddings: %w", err)
	}
	if len(vectors) != len(chunks) {
		return nil, fmt.Errorf("rag: embeddings вернул %d векторов для %d чанков", len(vectors), len(chunks))
	}
	dim := 0
	for i := range chunks {
		if len(vectors[i]) == 0 {
			return nil, fmt.Errorf("rag: пустой embedding для чанка %s", chunks[i].ID)
		}
		if dim == 0 {
			dim = len(vectors[i])
		}
		if len(vectors[i]) != dim {
			return nil, fmt.Errorf("rag: разная размерность embeddings: %d и %d", dim, len(vectors[i]))
		}
		chunks[i].Vector = vectors[i]
	}

	idx := &Index{
		Version:   1,
		CreatedAt: nowRFC3339(),
		Embedder:  EmbedderInfo{ID: embedder.ID(), Dim: dim},
		Chunking:  Chunking{Size: size, Overlap: overlap},
		Documents: documents,
		Chunks:    chunks,
	}
	if err := Save(out, idx); err != nil {
		return nil, err
	}
	return idx, nil
}
