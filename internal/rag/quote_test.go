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

func TestFormatCitationsKeepsOneLinePerQuote(t *testing.T) {
	hits := []Hit{{Source: "pdf", ChunkID: "doc:1"}}
	quotes := []Quote{{Source: "pdf", ChunkID: "doc:1", Text: strings.Repeat("очень длинная цитата ", 20)}}
	got := FormatCitations(hits, quotes)
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("citation block has %d lines, want 2: %q", len(lines), got)
	}
	if len([]rune(lines[1])) > 200 {
		t.Fatalf("citation line too long: %d runes", len([]rune(lines[1])))
	}
}

func TestFormatCitationsUsedOnlyReferenced(t *testing.T) {
	quotes := []Quote{
		{Source: "pdf", ChunkID: "doc:1", Text: "Первый."},
		{Source: "pdf", ChunkID: "doc:2", Text: "Второй."},
		{Source: "pdf", ChunkID: "doc:3", Text: "Третий."},
	}
	got := FormatCitationsUsed(quotes, map[int]bool{1: true, 3: true})
	want := "Источники и цитаты:\n" +
		"[1] «Первый.» (pdf · chunk doc:1)\n" +
		"[3] «Третий.» (pdf · chunk doc:3)"
	if got != want {
		t.Fatalf("FormatCitationsUsed = %q, want %q", got, want)
	}
	if strings.Contains(got, "doc:2") {
		t.Fatal("unused quote leaked into citation block")
	}
}

func TestFormatCitationsUsedEmptyWhenNoMarkers(t *testing.T) {
	quotes := []Quote{{Source: "pdf", ChunkID: "doc:1", Text: "Первый."}}
	if got := FormatCitationsUsed(quotes, nil); got != "" {
		t.Fatalf("FormatCitationsUsed = %q, want empty", got)
	}
}

func TestFormatCitationsInlineSource(t *testing.T) {
	hits := []Hit{
		{Source: "accumul.pdf", Section: "2. Разновидности", Page: 2, ChunkID: "doc:0005"},
		{Source: "accumul.pdf", Section: "2. Разновидности", Page: 3, ChunkID: "doc:0006"},
	}
	quotes := []Quote{
		{Source: "accumul.pdf", Section: "2. Разновидности", Page: 2, ChunkID: "doc:0005", Text: "Первый факт."},
		{Source: "accumul.pdf", Section: "2. Разновидности", Page: 3, ChunkID: "doc:0006", Text: "Второй факт."},
	}
	got := FormatCitations(hits, quotes)
	want := "Источники и цитаты:\n" +
		"[1] «Первый факт.» (accumul.pdf · 2. Разновидности · стр. 2 · chunk doc:0005)\n" +
		"[2] «Второй факт.» (accumul.pdf · 2. Разновидности · стр. 3 · chunk doc:0006)"
	if got != want {
		t.Errorf("FormatCitations = %q, want %q", got, want)
	}
}
