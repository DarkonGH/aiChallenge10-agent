package rag

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultIndexPath returns the JSON index path. RAG_INDEX overrides it.
func DefaultIndexPath() string {
	if path := strings.TrimSpace(os.Getenv("RAG_INDEX")); path != "" {
		return path
	}
	if dir := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); dir != "" {
		return filepath.Join(dir, "goagent", "rag", "index.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join("data", "rag", "index.json")
	}
	return filepath.Join(home, ".local", "share", "goagent", "rag", "index.json")
}

// Load reads a JSON index. A missing file returns (nil, nil).
func Load(path string) (*Index, error) {
	if strings.TrimSpace(path) == "" {
		path = DefaultIndexPath()
	}
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("rag index: %w", err)
	}
	var idx Index
	if err := json.Unmarshal(body, &idx); err != nil {
		return nil, fmt.Errorf("rag index %s: %w", path, err)
	}
	if idx.Version != 1 {
		return nil, fmt.Errorf("rag index %s: неподдерживаемая версия %d", path, idx.Version)
	}
	return &idx, nil
}

// Save writes the index atomically.
func Save(path string, idx *Index) error {
	if idx == nil {
		return fmt.Errorf("rag index: пустой индекс")
	}
	if strings.TrimSpace(path) == "" {
		path = DefaultIndexPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("rag index: %w", err)
	}
	body, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return fmt.Errorf("rag index: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".index-*.json")
	if err != nil {
		return fmt.Errorf("rag index: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("rag index: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("rag index: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("rag index: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("rag index: %w", err)
	}
	return nil
}

// StatsOf describes a loaded index.
func StatsOf(path string, idx *Index) Stats {
	out := Stats{Path: path, Strategy: idx.Chunking.Strategy}
	if idx == nil {
		return out
	}
	out.Documents = len(idx.Documents)
	out.Chunks = len(idx.Chunks)
	out.Embedder = idx.Embedder
	out.CreatedAt = idx.CreatedAt
	return out
}
