package rag

import (
	"strings"
	"testing"
)

func TestExpandCitationsInline(t *testing.T) {
	quotes := []Quote{{
		Source:  "pdf",
		Section: "2. Разновидности",
		Page:    2,
		ChunkID: "doc:0005",
		Text:    "Свинцово-сурьмянистые аккумуляторы.",
	}}
	got := ExpandCitations("Есть три типа [1].", quotes)
	want := "(pdf · 2. Разновидности · стр. 2 · chunk doc:0005 · «Свинцово-сурьмянистые аккумуляторы.»)"
	if !strings.Contains(got, want) {
		t.Fatalf("ExpandCitations = %q, want substring %q", got, want)
	}
}

func TestExpandCitationsLeavesInvalidMarkers(t *testing.T) {
	quotes := []Quote{{Source: "pdf", ChunkID: "doc:1", Text: "one"}}
	got := ExpandCitations("bad [2] and [0]", quotes)
	if got != "bad [2] and [0]" {
		t.Fatalf("ExpandCitations = %q, want invalid markers unchanged", got)
	}
}

func TestHasCitationMarkers(t *testing.T) {
	if !HasCitationMarkers("факт [1]") {
		t.Fatal("expected marker")
	}
	if HasCitationMarkers("нет ссылок") {
		t.Fatal("unexpected marker")
	}
}

func TestStripCitationMarkers(t *testing.T) {
	got := StripCitationMarkers("Факт [1] и ещё факт [2].")
	if got != "Факт и ещё факт." {
		t.Fatalf("StripCitationMarkers = %q", got)
	}
}

func TestCitationNumbers(t *testing.T) {
	got := CitationNumbers("Факт [1], ещё [2] и снова [1]; нулевой [0].")
	if len(got) != 2 || !got[1] || !got[2] {
		t.Fatalf("CitationNumbers = %#v, want {1,2}", got)
	}
}
