package rag

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
)

// Embedder turns texts into vectors. Dim may be zero before the first call
// for providers that discover the dimension from the response.
type Embedder interface {
	ID() string
	Dim() int
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// HashEmbedder is a deterministic, offline embedder for tests and demos.
// It has no semantic understanding: tokens are hashed into buckets.
type HashEmbedder struct {
	dim int
}

func NewHashEmbedder(dim int) *HashEmbedder {
	if dim <= 0 {
		dim = 64
	}
	return &HashEmbedder{dim: dim}
}

func (h *HashEmbedder) ID() string { return fmt.Sprintf("hash:%d", h.dim) }
func (h *HashEmbedder) Dim() int   { return h.dim }

func (h *HashEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		vec := make([]float32, h.dim)
		tokens := strings.Fields(strings.ToLower(text))
		if len(tokens) == 0 {
			tokens = []string{text}
		}
		for _, token := range tokens {
			sum := sha256.Sum256([]byte(token))
			idx := int(binary.BigEndian.Uint32(sum[:4])) % h.dim
			sign := float32(1)
			if sum[4]&1 == 1 {
				sign = -1
			}
			vec[idx] += sign
		}
		normalize(vec)
		out[i] = vec
	}
	return out, nil
}

// OpenAIEmbedder calls an OpenAI-compatible /v1/embeddings endpoint.
type OpenAIEmbedder struct {
	BaseURL string
	APIKey  string
	Model   string
	dim     int
	client  *http.Client
}

func NewOpenAIEmbedder(baseURL, apiKey, model string) *OpenAIEmbedder {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.openai.com/v1"
	}
	if strings.TrimSpace(model) == "" {
		model = "text-embedding-3-small"
	}
	return &OpenAIEmbedder{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		Model:   model,
		client:  &http.Client{Timeout: 60 * time.Second},
	}
}

func (e *OpenAIEmbedder) ID() string { return "openai:" + e.Model }
func (e *OpenAIEmbedder) Dim() int   { return e.dim }

func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	const batchSize = 32
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batchSize {
		end := start + batchSize
		if end > len(texts) {
			end = len(texts)
		}
		vecs, err := e.embedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vecs...)
	}
	return out, nil
}

func (e *OpenAIEmbedder) embedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	body, err := json.Marshal(map[string]any{
		"model": e.Model,
		"input": texts,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.BaseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if e.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.APIKey)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embeddings: %w", err)
	}
	defer resp.Body.Close()
	var payload struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("embeddings: ответ: %w", err)
	}
	if payload.Error != nil {
		return nil, fmt.Errorf("embeddings: %s", payload.Error.Message)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embeddings: HTTP %d", resp.StatusCode)
	}
	if len(payload.Data) != len(texts) {
		return nil, fmt.Errorf("embeddings: получено %d векторов на %d текстов", len(payload.Data), len(texts))
	}
	out := make([][]float32, len(payload.Data))
	for i := range payload.Data {
		if len(payload.Data[i].Embedding) == 0 {
			return nil, fmt.Errorf("embeddings: пустой вектор %d", i)
		}
		out[i] = payload.Data[i].Embedding
	}
	if e.dim == 0 {
		e.dim = len(out[0])
	}
	return out, nil
}

// NewEmbedderFromEnv builds the configured embedder. Explicit arguments win
// over environment variables.
func NewEmbedderFromEnv(provider, model, baseURL, apiKey string) (Embedder, error) {
	if provider == "" {
		provider = os.Getenv("EMBEDDING_PROVIDER")
	}
	if provider == "" {
		provider = "openai"
	}
	switch strings.ToLower(provider) {
	case "hash":
		return NewHashEmbedder(64), nil
	case "openai":
		if model == "" {
			model = os.Getenv("EMBEDDING_MODEL")
		}
		if model == "" {
			model = "text-embedding-3-small"
		}
		if baseURL == "" {
			baseURL = os.Getenv("EMBEDDING_BASE_URL")
		}
		if baseURL == "" {
			baseURL = os.Getenv("LLM_BASE_URL")
		}
		if apiKey == "" {
			apiKey = os.Getenv("EMBEDDING_API_KEY")
		}
		if apiKey == "" {
			apiKey = os.Getenv("OPENAI_API_KEY")
		}
		return NewOpenAIEmbedder(baseURL, apiKey, model), nil
	default:
		return nil, fmt.Errorf("неизвестный EMBEDDING_PROVIDER %q (ожидается openai или hash)", provider)
	}
}

// EmbedderForIndex recreates the embedder recorded in an index.
func EmbedderForIndex(idx *Index) (Embedder, error) {
	if idx == nil {
		return nil, fmt.Errorf("индекс не загружен")
	}
	id := idx.Embedder.ID
	if strings.HasPrefix(id, "hash:") {
		var dim int
		if _, err := fmt.Sscanf(id, "hash:%d", &dim); err != nil || dim <= 0 {
			dim = idx.Embedder.Dim
		}
		return NewHashEmbedder(dim), nil
	}
	if strings.HasPrefix(id, "openai:") {
		model := strings.TrimPrefix(id, "openai:")
		return NewOpenAIEmbedder(os.Getenv("EMBEDDING_BASE_URL"), os.Getenv("EMBEDDING_API_KEY"), model), nil
	}
	return nil, fmt.Errorf("неизвестный embedder %q", id)
}

func normalize(vec []float32) {
	var sum float64
	for _, v := range vec {
		sum += float64(v) * float64(v)
	}
	if sum == 0 {
		return
	}
	scale := float32(1 / math.Sqrt(sum))
	for i := range vec {
		vec[i] *= scale
	}
}

// Cosine returns the cosine similarity of two vectors.
func Cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}
