package main

import (
	"strings"
	"testing"

	"github.com/DarkonGH/aiChallenge10-agent/internal/history"
)

func TestToolCitationsDecodesPrefixBeforeHits(t *testing.T) {
	content := `<untrusted_tool_output source="mcp:rag/rag_search">
Данные внешнего инструмента.
{"query":"q","citations":"Источники и цитаты:\n[1] «quote»","quotes":[{"source":"pdf","section":"2","page":2,"chunk_id":"doc:1","text":"quote"}],"count":1,"hits":[{"text":"broken
</untrusted_tool_output>`
	citations, quotes, weak, refusal := toolCitations(content)
	_ = weak
	_ = refusal
	if citations == "" || len(quotes) != 1 {
		t.Fatalf("toolCitations = %q, %d quotes", citations, len(quotes))
	}
	if quotes[0].ChunkID != "doc:1" || quotes[0].Source != "pdf" {
		t.Fatalf("unexpected quote: %+v", quotes[0])
	}
}

func TestToolCitationsIgnoresPlainText(t *testing.T) {
	if citations, quotes, weak, refusal := toolCitations("просто текст"); citations != "" || len(quotes) != 0 || weak || refusal != "" {
		t.Fatalf("toolCitations = %q, %d", citations, len(quotes))
	}
}

func citationHistory(t *testing.T) *history.History {
	t.Helper()
	h, err := history.OpenHistory(t.TempDir(), "citation-test", "chat", "summary", "")
	if err != nil {
		t.Fatalf("OpenHistory: %v", err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

func toolContent() string {
	return `{"query":"q","citations":"Источники и цитаты:\n[1] «one»\n[2] «two»\n[3] «three»","quotes":[{"source":"pdf","chunk_id":"doc:1","text":"one"},{"source":"pdf","chunk_id":"doc:2","text":"two"},{"source":"pdf","chunk_id":"doc:3","text":"three"}],"count":3,"hits":[]}`
}

func TestEnsureCitationsUsesOnlyReferencedMarkers(t *testing.T) {
	h := citationHistory(t)
	h.AppendUser("вопрос")
	h.AppendTool("call-1", "rag_search", toolContent())

	a := &app{hist: h}
	got := a.ensureCitations("Первый факт [1], второй [2].")
	if !strings.Contains(got, "[1] «one»") || !strings.Contains(got, "[2] «two»") {
		t.Fatalf("missing referenced citations: %q", got)
	}
	if strings.Contains(got, "doc:3") || strings.Contains(got, "[3]") {
		t.Fatalf("unused citation leaked: %q", got)
	}
}

func TestEnsureCitationsRefusalHasNoBlock(t *testing.T) {
	h := citationHistory(t)
	h.AppendUser("вопрос")
	h.AppendTool("call-1", "rag_search", toolContent())

	a := &app{hist: h}
	answer := "Не знаю. Уточните вопрос."
	if got := a.ensureCitations(answer); got != answer {
		t.Fatalf("refusal got citations: %q", got)
	}
}

func TestEnsureCitationsStripsModelCitationBlockOnRefusal(t *testing.T) {
	h := citationHistory(t)
	h.AppendUser("вопрос")
	h.AppendTool("call-1", "rag_search", toolContent())

	a := &app{hist: h}
	answer := "Не знаю. Уточните вопрос.\n\nИсточники и цитаты:\n[1] «one»"
	got := a.ensureCitations(answer)
	if strings.Contains(got, "Источники") || strings.Contains(got, "[1]") {
		t.Fatalf("refusal block survived: %q", got)
	}
}

func TestEnsureCitationsWeakContextHasNoBlock(t *testing.T) {
	h := citationHistory(t)
	h.AppendUser("вопрос")
	h.AppendTool("call-1", "rag_search", `{"query":"q","weak_context":true,"refusal":"Не знаю. Уточните вопрос.","citations":"","quotes":[],"count":5,"hits":[]}`)

	a := &app{hist: h}
	answer := "Не знаю. Уточните вопрос."
	if got := a.ensureCitations(answer); got != answer {
		t.Fatalf("weak refusal got citations: %q", got)
	}
}

func TestEnsureCitationsFallsBackToAllWhenNoMarkers(t *testing.T) {
	h := citationHistory(t)
	h.AppendUser("вопрос")
	h.AppendTool("call-1", "rag_search", toolContent())

	a := &app{hist: h}
	got := a.ensureCitations("Ответ без номеров.")
	if !strings.Contains(got, "[1] «one»") || !strings.Contains(got, "[3] «three»") {
		t.Fatalf("fallback block incomplete: %q", got)
	}
}

func TestEnsureCitationsDoesNotDuplicateExistingBlock(t *testing.T) {
	h := citationHistory(t)
	h.AppendUser("вопрос")
	h.AppendTool("call-1", "rag_search", toolContent())

	a := &app{hist: h}
	answer := "Факт [1].\n\nИсточники и цитаты:\n[1] «one»"
	if got := a.ensureCitations(answer); got != answer {
		t.Fatalf("existing block changed: %q", got)
	}
}
