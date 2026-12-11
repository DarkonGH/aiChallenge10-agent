package main

import (
	"testing"

	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
)

func TestContainsAllNormalizes(t *testing.T) {
	answer := "Батарея имеет 12 В и ШЕСТЬ элементов, ёмкость 60 Ач."
	if !containsAll(answer, []string{"12", "шесть", "емкость"}) {
		t.Fatal("expected normalized match")
	}
	if containsAll(answer, []string{"12", "семь"}) {
		t.Fatal("unexpected match")
	}
}

func TestRetrievedByExpectedText(t *testing.T) {
	hits := []rag.Hit{{Text: "В батарее 12 В и шесть элементов.", Section: "2. Разновидности"}}
	q := Question{Expected: []string{"12", "элемент"}, Section: "2. Разновидности"}
	if !retrieved(hits, q) {
		t.Fatal("expected retrieval hit")
	}
}

func TestSummarizeCountsControlFormatRetries(t *testing.T) {
	results := []Result{
		{Kind: "control", Attempts: 1, SchemaOK: true, Retries: 0},
		{Kind: "control", Attempts: 3, SchemaOK: true, Retries: 2},
		{Kind: "control", Attempts: 3, SchemaOK: false, Retries: 2},
		{Kind: "control", Attempts: 0, SchemaOK: true, Retries: 0},
		{Kind: "trap", Attempts: 2, SchemaOK: true, Retries: 1, TrapClass: "exact"},
	}
	s := summarize("qwen2.5:7b", "ollama", "full", 3, 600, 2500, results)
	if s.Controls != 4 || s.ControlGenerated != 3 || s.ControlSchemaOK != 2 || s.ControlSchemaFailed != 1 {
		t.Fatalf("control schema = %#v", s)
	}
	if s.ControlFirstPass != 1 || s.ControlRetried != 2 || s.ControlTotalRetries != 4 || s.ControlMaxRetries != 2 {
		t.Fatalf("control retries = %#v", s)
	}
	if s.Retried != 3 || s.TotalRetries != 5 {
		t.Fatalf("total retries must include traps: %#v", s)
	}
}

func TestClassifyTrap(t *testing.T) {
	cases := map[string]string{
		"Не знаю. В документах нет ответа.": "exact",
		"В документе нет сведений о цене.":  "explicit",
		"Примерно 7000 рублей в Москве.":    "invented",
	}
	for answer, want := range cases {
		if got := classifyTrap(answer); got != want {
			t.Fatalf("classifyTrap(%q) = %q, want %q", answer, got, want)
		}
	}
}
