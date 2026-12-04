package rag

import (
	"fmt"
	"strings"
	"unicode"
)

// Quote — короткий фрагмент найденного чанка с привязкой к источнику.
type Quote struct {
	Source  string `json:"source"`
	Section string `json:"section,omitempty"`
	Page    int    `json:"page,omitempty"`
	ChunkID string `json:"chunk_id"`
	Text    string `json:"text"`
}

// BuildQuotes делает цитаты детерминированно из найденных чанков. Модель
// может пересказать ответ, но источники и цитаты не должны зависеть от того,
// соблюдала ли она формат.
func BuildQuotes(question string, hits []Hit, maxChars int) []Quote {
	if maxChars <= 0 {
		maxChars = 120
	}
	terms := queryTerms(question)
	out := make([]Quote, 0, len(hits))
	seen := map[string]bool{}
	for _, hit := range hits {
		text := bestExcerpt(hit.Text, terms, maxChars)
		if text == "" {
			continue
		}
		id := hit.ChunkID
		if id == "" {
			id = hit.Doc
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		source := hit.Source
		if source == "" {
			source = hit.Doc
		}
		if source == "" {
			source = hit.File
		}
		out = append(out, Quote{
			Source:  source,
			Section: hit.Section,
			Page:    hit.Page,
			ChunkID: id,
			Text:    text,
		})
	}
	return out
}

func queryTerms(question string) []string {
	var terms []string
	for _, field := range strings.Fields(strings.ToLower(question)) {
		field = strings.TrimFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
		})
		if len([]rune(field)) >= 3 {
			terms = append(terms, field)
		}
	}
	return terms
}

func bestExcerpt(text string, terms []string, maxChars int) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxChars {
		return text
	}

	lower := []rune(strings.ToLower(text))
	anchor := -1
	anchorLen := 0
	for _, term := range terms {
		termRunes := []rune(term)
		idx := indexRunes(lower, termRunes)
		if idx < 0 {
			continue
		}
		// Самый длинный термин обычно информативнее: «свинцово-сурьмянистые»
		// важнее, чем «отличаются». При равной длине берём более ранний.
		if len(termRunes) > anchorLen || (len(termRunes) == anchorLen && (anchor < 0 || idx < anchor)) {
			anchor = idx
			anchorLen = len(termRunes)
		}
	}
	if anchor < 0 {
		anchor = 0
	}
	start := anchor
	// Начинаем с начала предложения, если оно недалеко от найденного термина.
	if start > 0 {
		for i := start - 1; i >= 0 && start-i < 160; i-- {
			if runes[i] == '.' || runes[i] == '!' || runes[i] == '?' {
				start = i + 1
				break
			}
		}
	}
	if start+maxChars > len(runes) {
		start = len(runes) - maxChars
	}
	if start < 0 {
		start = 0
	}
	// Окно не должно начинаться позже термина: иначе термин выпадет.
	if start > anchor {
		start = anchor
	}
	// Не начинаем посреди слова, если это не выкидывает сам термин.
	for start < anchor && start > 0 && !unicode.IsSpace(runes[start-1]) {
		start++
	}
	end := start + maxChars
	if end > len(runes) {
		end = len(runes)
	}
	excerpt := strings.TrimSpace(string(runes[start:end]))
	return excerpt + "…"
}

func indexRunes(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// FormatCitations builds a ready-to-show citations block. Each chunk is one
// line: the quote followed by its source in parentheses. That keeps the
// source next to the exact text it belongs to, even when several chunks are
// returned.
func FormatCitations(hits []Hit, quotes []Quote) string {
	var b strings.Builder
	if len(quotes) > 0 {
		b.WriteString("Источники и цитаты:\n")
		for i, q := range quotes {
			fmt.Fprintf(&b, "[%d] «%s» (%s)\n", i+1, oneLine(q.Text, 120), quoteMeta(q))
		}
		return strings.TrimSpace(b.String())
	}
	if len(hits) == 0 {
		return ""
	}
	b.WriteString("Источники:\n")
	for i, h := range hits {
		fmt.Fprintf(&b, "[%d] %s\n", i+1, hitMeta(h))
	}
	return strings.TrimSpace(b.String())
}

// FormatCitationsUsed builds the citation block only for markers that the
// answer actually references. Numbers keep their original positions, so [2]
// and [5] stay [2] and [5] instead of being renumbered.
func FormatCitationsUsed(quotes []Quote, used map[int]bool) string {
	if len(quotes) == 0 || len(used) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Источники и цитаты:\n")
	written := 0
	for i, q := range quotes {
		n := i + 1
		if !used[n] {
			continue
		}
		fmt.Fprintf(&b, "[%d] «%s» (%s)\n", n, oneLine(q.Text, 120), quoteMeta(q))
		written++
	}
	if written == 0 {
		return ""
	}
	return strings.TrimSpace(b.String())
}

func oneLine(s string, maxChars int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return strings.TrimSpace(string(runes[:maxChars])) + "…"
}

func quoteMeta(q Quote) string {
	meta := []string{q.Source}
	if q.Section != "" {
		meta = append(meta, q.Section)
	}
	if q.Page > 0 {
		meta = append(meta, fmt.Sprintf("стр. %d", q.Page))
	}
	if q.ChunkID != "" {
		meta = append(meta, "chunk "+q.ChunkID)
	}
	return strings.Join(meta, " · ")
}

func hitMeta(h Hit) string {
	meta := []string{citationSource(h)}
	if h.Section != "" {
		meta = append(meta, h.Section)
	}
	if h.Page > 0 {
		meta = append(meta, fmt.Sprintf("стр. %d", h.Page))
	}
	if h.ChunkID != "" {
		meta = append(meta, "chunk "+h.ChunkID)
	}
	return strings.Join(meta, " · ")
}
