package rag

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

func TestCleanRewrite(t *testing.T) {
	cases := map[string]string{
		"1. запрос в кавычках": "запрос в кавычках",
		"- `rag_list`":         "rag_list",
		"Запрос: свинцово-кальциевые АКБ":    "свинцово-кальциевые АКБ",
		"query: vector_score\nвторой запрос": "vector_score",
		"  «гибридные аккумуляторы»  ":       "гибридные аккумуляторы",
	}
	for raw, want := range cases {
		if got := cleanRewrite(raw); got != want {
			t.Errorf("cleanRewrite(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPreserveIdentifiers(t *testing.T) {
	got := preserveIdentifiers("Что делает rag_list и где RAG_INDEX?", "что делает список индексов")
	for _, token := range []string{"rag_list", "RAG_INDEX"} {
		if !strings.Contains(got, token) {
			t.Errorf("preserveIdentifiers() = %q, missing %q", got, token)
		}
	}
	if got := preserveIdentifiers("версия v1.8.0", "версия"); !strings.Contains(got, "v1.8.0") {
		t.Errorf("preserveIdentifiers() = %q, missing version", got)
	}
}

func TestRewriterRewrite(t *testing.T) {
	var gotSystem, gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		for _, m := range req.Messages {
			if m.Role == "system" {
				gotSystem = m.Content
			}
			if m.Role == "user" {
				gotUser = m.Content
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": "1. «свинцово-кальциевые и гибридные аккумуляторы»"},
			}},
		})
	}))
	defer srv.Close()

	rw := NewRewriter(llm.NewChatClientAt(srv.URL, "test-key"), "test-model")
	got, err := rw.Rewrite(context.Background(), "Чем отличаются свинцово-кальциевые аккумуляторы?")
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if got.Query != "свинцово-кальциевые и гибридные аккумуляторы" {
		t.Errorf("query = %q", got.Query)
	}
	if got.Original == "" || gotSystem == "" || gotUser == "" {
		t.Errorf("empty prompt/original: %#v system=%q user=%q", got, gotSystem, gotUser)
	}
	if !strings.Contains(gotSystem, "поисковый запрос") {
		t.Errorf("system prompt does not describe rewrite: %q", gotSystem)
	}
}
