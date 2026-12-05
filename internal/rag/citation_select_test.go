package rag

import (
	"strings"
	"testing"
)

func TestSelectQuotesForAnswerRemapsCollidingMarkers(t *testing.T) {
	quotes := []Quote{
		{ChunkID: "100", Text: "Пламя защитные вентиляционные пробки и установочные элементы."},
		{ChunkID: "219", Text: "Помещение следует вентилировать: содержание водорода не должно превышать 4%, иначе возможен взрыв."},
		{ChunkID: "218", Text: "При заряде водород накапливается в свободном объёме аккумулятора."},
	}
	answer := strings.Join([]string{
		"- Помещение надо вентилировать: водорода не больше 4%, иначе возможен взрыв [1].",
		"- При заряде водород накапливается в свободном объёме [2].",
	}, "\n")

	got := SelectQuotesForAnswer(answer, quotes)
	if got[1].ChunkID != "219" {
		t.Fatalf("marker [1] = %q, want 219", got[1].ChunkID)
	}
	if got[2].ChunkID != "218" {
		t.Fatalf("marker [2] = %q, want 218", got[2].ChunkID)
	}
}

func TestSelectQuotesForAnswerFindsCorrectChunk(t *testing.T) {
	quotes := []Quote{
		{ChunkID: "203", Text: "Саморазряд и поведение кальциевых аккумуляторов."},
		{ChunkID: "123", Text: "Однако сурьма переходит в электролит и снижает расход воды."},
	}
	answer := "Однако сурьма переходит в электролит и снижает расход воды [1]."
	got := SelectQuotesForAnswer(answer, quotes)
	if got[1].ChunkID != "123" {
		t.Fatalf("marker [1] = %q, want 123", got[1].ChunkID)
	}
}

func TestSelectQuotesForAnswerQ10RealFragments(t *testing.T) {
	quotes := []Quote{
		{ChunkID: "100", Text: "Пламя защитные вентиляционные пробки и установочные элементы (включая соединители и изолирующие крышки соединителей) поставляются вместе с аккумуляторами."},
		{ChunkID: "34", Text: "На рисунке 8 изображено, как быстро уменьшается срок их службы при работе в режиме постоянного подзаряда при повышении напряжения."},
		{ChunkID: "219", Text: "безопасности помещение следует вентилировать, так как для предотвращения взрыва в атмосфере не должно быть содержания водорода в концентрации больше 4%."},
		{ChunkID: "218", Text: "водорода (из-за сброса излишнего давления при перезаряде батарей). В целях безопасности помещение следует вентилировать, так как для предотвращения взрыва в атмосфере не должно быть содержания водорода."},
	}
	answer := "- Помещение, где эксплуатируются герметизированные свинцово-кислотные батареи, надо вентилировать: содержание водорода в атмосфере не должно превышать 4%, иначе возможен взрыв [1].\n- При заряде водород выделяется и накапливается в свободном объёме аккумулятора — это и есть причина требования к вентиляции [2]."
	got := SelectQuotesForAnswer(answer, quotes)
	if got[1].ChunkID != "219" {
		t.Fatalf("marker [1] = %q, want 219", got[1].ChunkID)
	}
	if got[2].ChunkID != "218" {
		t.Fatalf("marker [2] = %q, want 218", got[2].ChunkID)
	}
}

func TestCompactCitationMap(t *testing.T) {
	answer := "Первый факт [1], второй [3]."
	text, picked := CompactCitationMap(answer, map[int]Quote{
		1: {ChunkID: "a", Text: "one"},
		3: {ChunkID: "c", Text: "three"},
	})
	if !strings.Contains(text, "[1]") || !strings.Contains(text, "[2]") || strings.Contains(text, "[3]") {
		t.Fatalf("markers not compacted: %q", text)
	}
	if picked[1].ChunkID != "a" || picked[2].ChunkID != "c" {
		t.Fatalf("map not compacted: %+v", picked)
	}
}

func TestCompactCitationMapDedupesChunk(t *testing.T) {
	answer := "Первый [1], второй [3]."
	text, picked := CompactCitationMap(answer, map[int]Quote{
		1: {ChunkID: "same", Text: "one"},
		3: {ChunkID: "same", Text: "one"},
	})
	if len(picked) != 1 {
		t.Fatalf("duplicate chunk not deduped: %+v", picked)
	}
	if strings.Contains(text, "[3]") || !strings.Contains(text, "[1]") {
		t.Fatalf("markers not deduped: %q", text)
	}
}

func TestCompactCitationMapCollapsesPunctuatedDuplicate(t *testing.T) {
	text, _ := CompactCitationMap("Факт [1], [3].", map[int]Quote{
		1: {ChunkID: "same", Text: "one"},
		3: {ChunkID: "same", Text: "one"},
	})
	if text != "Факт [1]." {
		t.Fatalf("duplicate not collapsed: %q", text)
	}
}

func TestFormatCitationMapSorted(t *testing.T) {
	got := FormatCitationMap(map[int]Quote{
		2: {Source: "pdf", ChunkID: "b", Text: "second"},
		1: {Source: "pdf", ChunkID: "a", Text: "first"},
	})
	if !strings.Contains(got, "[1] «first»") || !strings.Contains(got, "[2] «second»") {
		t.Fatalf("unexpected citations:\n%s", got)
	}
	if strings.Index(got, "[1]") > strings.Index(got, "[2]") {
		t.Fatalf("citations are not sorted:\n%s", got)
	}
}
