package rag

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	strategy := strings.ToLower(strings.TrimSpace(opts.Strategy))
	if strategy == "" {
		strategy = "structural"
	}
	if strategy != "structural" && strategy != "fixed" {
		return nil, fmt.Errorf("rag: неизвестная стратегия chunking %q (ожидается structural или fixed)", strategy)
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
		pages, err := ExtractWithStrategy(file, strategy)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		docID := hex.EncodeToString(sum[:])[:16]
		source := sourceOf(file)
		title := documentTitle(file, source, pages)
		path := filepath.ToSlash(file)
		docName := filepath.Base(path)
		var docChunks []Chunk
		switch {
		case strategy == "structural" && source == "markdown":
			if len(pages) > 0 {
				docChunks = ChunkMarkdown(docName, docID, pages[0].Text, size, overlap, title)
			}
		case strategy == "structural" && source == "log":
			if len(pages) > 0 {
				docChunks = ChunkLog(docName, docID, pages[0].Text, size, overlap, title)
			}
		default:
			docChunks = ChunkDocument(docName, docID, pages, size, overlap)
		}
		if len(docChunks) == 0 {
			continue
		}
		for i := range docChunks {
			docChunks[i].File = path
			docChunks[i].ChunkID = docChunks[i].ID
			docChunks[i].Source = source
			docChunks[i].Title = title
			if docChunks[i].Section == "" {
				docChunks[i].Section = docChunks[i].Heading
			}
			if docChunks[i].Section == "" {
				docChunks[i].Section = title
			}
		}
		if strategy == "structural" {
			docChunks = mergeTinyChunks(docChunks, 80)
		}
		docChunks = carryChunkOverlap(docChunks, overlap, strategy == "structural")
		documents = append(documents, Document{
			Path:   path,
			File:   filepath.Base(path),
			Title:  title,
			Source: source,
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
		Chunking:  Chunking{Size: size, Overlap: overlap, Strategy: strategy},
		Documents: documents,
		Chunks:    chunks,
	}
	if err := Save(out, idx); err != nil {
		return nil, err
	}
	return idx, nil
}

// sourceOf returns a coarse origin type for a chunk's file.
func sourceOf(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return "pdf"
	case ".md", ".markdown":
		return "markdown"
	case ".log":
		return "log"
	case ".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".c", ".h", ".cpp",
		".rs", ".java", ".rb", ".sh", ".bash":
		return "code"
	default:
		return "text"
	}
}

// documentTitle prefers an explicit heading or PDF title line and falls back
// to the file name. It is stored once per document and copied into chunks.
func documentTitle(path, source string, pages []Page) string {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if source == "markdown" || source == "pdf" {
		for _, page := range pages {
			for _, line := range strings.Split(page.Text, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				if strings.HasPrefix(line, "#") {
					return strings.TrimSpace(strings.TrimLeft(line, "#"))
				}
				if source == "pdf" && len([]rune(line)) <= 200 {
					return line
				}
			}
		}
	}
	return base
}

// pageSection returns a readable section label for a PDF page. PDFs rarely
// have Markdown headings, so the first non-empty line is the best available
// anchor; the document title is the fallback.
func pageSection(pages []Page, number int, fallback string) string {
	for _, page := range pages {
		if page.Number != number {
			continue
		}
		for _, line := range strings.Split(page.Text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if len([]rune(line)) > 120 {
				break
			}
			return line
		}
	}
	return fallback
}
