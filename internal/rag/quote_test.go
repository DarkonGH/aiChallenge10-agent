package rag

import (
	"strings"
	"testing"
)

func TestBuildQuotesExcerptAndMetadata(t *testing.T) {
	hits := []Hit{
		{
			Doc:     "accumul.pdf",
			Source:  "accumul.pdf",
			Section: "2. Разновидности аккумуляторов",
			Page:    2,
			ChunkID: "doc:0005",
			Text:    "Свинцово-сурьмянистые аккумуляторы отличаются тем, что в свинец добавляют сурьму. Это самый распространённый тип.",
		},
	}
	quotes := BuildQuotes("Чем отличаются свинцово-сурьмянистые аккумуляторы?", hits, 80)
	if len(quotes) != 1 {
		t.Fatalf("quotes = %d, want 1", len(quotes))
	}
	q := quotes[0]
	if q.Source != "accumul.pdf" || q.Section != hits[0].Section || q.Page != 2 || q.ChunkID != "doc:0005" {
		t.Errorf("metadata = %#v", q)
	}
	if !strings.Contains(q.Text, "сурьмянистые") {
		t.Errorf("quote does not contain query term: %q", q.Text)
	}
	if len([]rune(q.Text)) > 81 {
		t.Errorf("quote too long: %d runes", len([]rune(q.Text)))
	}
}

func TestBuildQuotesShortTextAndDedup(t *testing.T) {
	hits := []Hit{
		{Doc: "a.md", ChunkID: "same", Text: "Короткий факт."},
		{Doc: "b.md", ChunkID: "same", Text: "Другой текст."},
	}
	quotes := BuildQuotes("факт", hits, 0)
	if len(quotes) != 1 {
		t.Fatalf("quotes = %d, want dedup to 1", len(quotes))
	}
	if quotes[0].Text != "Короткий факт." {
		t.Errorf("short text changed: %q", quotes[0].Text)
	}
}

func TestBuildQuotesFallsBackToFirstChars(t *testing.T) {
	long := strings.Repeat("слово ", 40)
	quotes := BuildQuotes("нет-такого-термина", []Hit{{Doc: "x", ChunkID: "x1", Text: long}}, 30)
	if len(quotes) != 1 {
		t.Fatalf("quotes = %d, want 1", len(quotes))
	}
	if !strings.HasSuffix(quotes[0].Text, "…") {
		t.Errorf("expected ellipsis, got %q", quotes[0].Text)
	}
	if len([]rune(quotes[0].Text)) > 31 {
		t.Errorf("quote too long: %d runes", len([]rune(quotes[0].Text)))
	}
}
