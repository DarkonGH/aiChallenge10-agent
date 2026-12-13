package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOllamaClientChatSendsFormatAndMetrics(t *testing.T) {
	var got struct {
		Model    string          `json:"model"`
		Messages []ollamaMessage `json:"messages"`
		Stream   bool            `json:"stream"`
		Think    *bool           `json:"think"`
		Format   any             `json:"format"`
		Options  struct {
			NumCtx      int     `json:"num_ctx"`
			NumPredict  int     `json:"num_predict"`
			Temperature float64 `json:"temperature"`
			Seed        int     `json:"seed"`
		} `json:"options"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Fatalf("path = %s", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"model":"qwen2.5:7b",
			"message":{"role":"assistant","content":"ok"},
			"done":true,
			"done_reason":"stop",
			"prompt_eval_count":123,
			"eval_count":45,
			"total_duration":1000000,
			"eval_duration":500000
		}`))
	}))
	defer srv.Close()

	c := NewOllamaClientAt(srv.URL)
	schema := map[string]any{"type": "object"}
	noThink := false
	resp, err := c.Chat(context.Background(), "qwen2.5:7b", []Message{
		{Role: "system", Content: "s"},
		{Role: "user", Content: "u"},
	}, OllamaOptions{NumCtx: 4096, NumPredict: 128, Temperature: 0, Seed: 42, Think: &noThink, Format: schema})
	if err != nil {
		t.Fatal(err)
	}
	if got.Stream {
		t.Fatal("stream must be false")
	}
	if got.Options.NumCtx != 4096 || got.Options.NumPredict != 128 {
		t.Fatalf("options = %#v", got.Options)
	}
	if got.Options.Temperature != 0 || got.Options.Seed != 42 {
		t.Fatalf("generation options = %#v", got.Options)
	}
	if got.Think == nil || *got.Think {
		t.Fatalf("think = %#v, want false", got.Think)
	}
	if got.Format == nil {
		t.Fatal("format schema lost")
	}
	if resp.Content != "ok" || resp.PromptEvalCount != 123 || resp.EvalCount != 45 {
		t.Fatalf("response = %#v", resp)
	}
}

func TestOllamaClientRejectsMissingModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"name":"qwen2.5:7b"}]}`))
	}))
	defer srv.Close()

	c := NewOllamaClientAt(srv.URL)
	if err := c.CheckModel(context.Background(), "missing:7b"); err == nil {
		t.Fatal("expected missing model error")
	}
	if err := c.CheckModel(context.Background(), "qwen2.5:7b"); err != nil {
		t.Fatal(err)
	}
}
