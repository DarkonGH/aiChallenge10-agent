// Package rag builds and queries a small semantic index over local documents.
package rag

import "time"

// Document describes one indexed source file.
type Document struct {
	Path   string `json:"path"`
	File   string `json:"file,omitempty"`
	Title  string `json:"title,omitempty"`
	Source string `json:"source,omitempty"`
	SHA256 string `json:"sha256"`
	Pages  int    `json:"pages"`
	Chunks int    `json:"chunks"`
}

// Chunk is one retrievable piece of a document.
type Chunk struct {
	ID      string    `json:"id"`
	ChunkID string    `json:"chunk_id,omitempty"`
	Doc     string    `json:"doc"`
	File    string    `json:"file,omitempty"`
	Source  string    `json:"source,omitempty"`
	Title   string    `json:"title,omitempty"`
	Section string    `json:"section,omitempty"`
	Page    int       `json:"page,omitempty"`
	Heading string    `json:"heading,omitempty"`
	Ordinal int       `json:"ordinal"`
	Text    string    `json:"text"`
	Vector  []float32 `json:"vector"`
}

// EmbedderInfo records which model produced the vectors.
type EmbedderInfo struct {
	ID  string `json:"id"`
	Dim int    `json:"dim"`
}

// Chunking records the split parameters so an index can be rebuilt.
type Chunking struct {
	Size     int    `json:"size"`
	Overlap  int    `json:"overlap"`
	Strategy string `json:"strategy,omitempty"`
}

// Index is the on-disk JSON index.
type Index struct {
	Version   int          `json:"version"`
	CreatedAt string       `json:"created_at"`
	Embedder  EmbedderInfo `json:"embedder"`
	Chunking  Chunking     `json:"chunking"`
	Documents []Document   `json:"documents"`
	Chunks    []Chunk      `json:"chunks"`
}

// Hit is one search result. Score is the final score in the selected mode;
// VectorScore and LexicalScore keep the stage-specific values for hybrid output.
type Hit struct {
	Score        float64 `json:"score"`
	VectorScore  float64 `json:"vector_score,omitempty"`
	LexicalScore float64 `json:"lexical_score,omitempty"`
	Doc          string  `json:"doc"`
	File         string  `json:"file,omitempty"`
	Source       string  `json:"source,omitempty"`
	Title        string  `json:"title,omitempty"`
	Section      string  `json:"section,omitempty"`
	Page         int     `json:"page,omitempty"`
	Heading      string  `json:"heading,omitempty"`
	ChunkID      string  `json:"chunk_id"`
	Text         string  `json:"text"`
}

// Page is extracted text from one PDF page or one text file.
type Page struct {
	Number  int
	Text    string
	Section string
}

// BuildOptions controls indexing.
type BuildOptions struct {
	Roots     []string
	ChunkSize int
	Overlap   int
	Strategy  string
	Embedder  Embedder
}

// Stats is returned by the MCP stats tool.
type Stats struct {
	Path      string       `json:"path"`
	Documents int          `json:"documents"`
	Chunks    int          `json:"chunks"`
	Strategy  string       `json:"strategy,omitempty"`
	Embedder  EmbedderInfo `json:"embedder"`
	CreatedAt string       `json:"created_at"`
}

func nowRFC3339() string { return time.Now().UTC().Format(time.RFC3339) }

// chunkIdentity returns the stable ID used for de-duplication. Older indexes
// populate ID, while hand-built indexes in tests may only set ChunkID.
func chunkIdentity(chunk Chunk) string {
	if chunk.ID != "" {
		return chunk.ID
	}
	return chunk.ChunkID
}
