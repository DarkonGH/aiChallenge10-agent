package rag

import (
	"strings"
	"testing"
)

func testChunk(id, text string) Hit {
	return Hit{ChunkID: id, Doc: "doc.pdf", Source: "doc.pdf", Text: text}
}

func TestContextWindowKeepsTopN(t *testing.T) {
	hits := []Hit{testChunk("a", "one"), testChunk("b", "two"), testChunk("c", "three")}
	res := ApplyContext(hits, ContextOptions{Mode: ContextWindow, Window: 2})
	if len(res.Hits) != 2 || res.Hits[0].ChunkID != "a" || res.Hits[1].ChunkID != "b" {
		t.Fatalf("hits = %#v", res.Hits)
	}
	if res.ContextChars != len("one")+len("two") {
		t.Fatalf("chars = %d", res.ContextChars)
	}
}

func TestContextSummaryKeepsRelevantSentenceVerbatim(t *testing.T) {
	text := "8. Проблемы хранения\n" +
		"Глубокий переразряд вызывает сульфатацию пластин.\n" +
		"Розничная цена батареи в Москве высокая.\n" +
		"Хранить аккумулятор нужно в заряженном состоянии."
	hits := []Hit{testChunk("c1", text)}
	res := ApplyContext(hits, ContextOptions{
		Mode:          ContextSummary,
		Query:         "чем опасен глубокий переразряд",
		MaxChunkChars: 100,
	})
	if len(res.Hits) != 1 {
		t.Fatalf("hits = %d", len(res.Hits))
	}
	got := res.Hits[0].Text
	if !strings.Contains(got, "сульфатацию") {
		t.Fatalf("relevant sentence lost:\n%s", got)
	}
	if strings.Contains(got, "Розничная цена") {
		t.Fatalf("irrelevant sentence kept:\n%s", got)
	}
	for _, sentence := range strings.Split(got, "\n") {
		if sentence != "" && !strings.Contains(text, sentence) {
			t.Fatalf("sentence is not a verbatim substring: %q", sentence)
		}
	}
	if len(res.Stats) != 1 || res.Stats[0].ContextChars >= res.Stats[0].OriginalChars {
		t.Fatalf("stats = %#v", res.Stats)
	}
}

func TestContextFactsDropsChunksWithoutFacts(t *testing.T) {
	hits := []Hit{
		testChunk("c1", "Введение. Хранить аккумулятор следует в заряженном состоянии. Цена не важна."),
		testChunk("c2", "Реклама. Купите модификатор Омега. Скидка 10%."),
	}
	res := ApplyContext(hits, ContextOptions{
		Mode:          ContextFacts,
		Query:         "как хранить аккумулятор",
		MaxTotalChars: 200,
	})
	if len(res.Hits) != 1 || res.Hits[0].ChunkID != "c1" {
		t.Fatalf("hits = %#v", res.Hits)
	}
	if !strings.Contains(res.Hits[0].Text, "заряженном") {
		t.Fatalf("fact lost: %q", res.Hits[0].Text)
	}
}

func TestContextFactsBudget(t *testing.T) {
	hits := []Hit{
		testChunk("c1", "Хранить аккумулятор нужно в заряженном состоянии при низкой температуре."),
		testChunk("c2", "Хранить аккумулятор нельзя разряженным."),
	}
	res := ApplyContext(hits, ContextOptions{
		Mode:          ContextFacts,
		Query:         "хранение аккумулятора",
		MaxTotalChars: 60,
	})
	total := 0
	for _, h := range res.Hits {
		total += len([]rune(h.Text))
	}
	if total > 60 {
		t.Fatalf("budget exceeded: %d > 60\n%#v", total, res.Hits)
	}
}

func TestParseContextMode(t *testing.T) {
	for _, want := range []ContextMode{ContextFull, ContextWindow, ContextSummary, ContextFacts} {
		got, err := ParseContextMode(string(want))
		if err != nil || got != want {
			t.Fatalf("ParseContextMode(%q) = %q, %v", want, got, err)
		}
	}
	if _, err := ParseContextMode("unknown"); err == nil {
		t.Fatal("expected error")
	}
}

func TestSplitSentencesDoesNotSplitDecimals(t *testing.T) {
	got := splitSentences("Напряжение 12.6 В. Затем заряд.")
	if len(got) != 2 || !strings.Contains(got[0], "12.6") {
		t.Fatalf("sentences = %#v", got)
	}
}
