package rag

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// NormalizeText приводит переводы строк к \n и убирает края.
func NormalizeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

// ChunkText режет текст на куски не больше size рун с перекрытием overlap.
// Сначала пробует границы абзацев, затем слов; посреди слова не режет.
func ChunkText(text string, size, overlap int) []string {
	text = NormalizeText(text)
	if text == "" {
		return nil
	}
	if size <= 0 {
		size = 1000
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}

	var chunks []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
	}

	for _, paragraph := range strings.Split(text, "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		if utf8.RuneCountInString(paragraph) > size {
			flush()
			chunks = append(chunks, splitLong(paragraph, size, overlap)...)
			continue
		}
		if cur.Len() > 0 && utf8.RuneCountInString(cur.String())+2+utf8.RuneCountInString(paragraph) > size {
			prev := cur.String()
			flush()
			if tail := tailRunes(prev, overlap); tail != "" {
				cur.WriteString(tail)
				cur.WriteString("\n\n")
			}
		}
		if cur.Len() > 0 {
			cur.WriteString("\n\n")
		}
		cur.WriteString(paragraph)
	}
	flush()
	return chunks
}

func splitLong(text string, size, overlap int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var out []string
	var cur strings.Builder
	for _, word := range words {
		if cur.Len() > 0 && utf8.RuneCountInString(cur.String())+1+utf8.RuneCountInString(word) > size {
			prev := strings.TrimSpace(cur.String())
			if prev != "" {
				out = append(out, prev)
			}
			cur.Reset()
			if tail := tailRunes(prev, overlap); tail != "" {
				cur.WriteString(tail)
				cur.WriteString(" ")
			}
		}
		if cur.Len() > 0 {
			cur.WriteString(" ")
		}
		cur.WriteString(word)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func tailRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	start := len(r) - n
	for start < len(r) && r[start] != ' ' && r[start] != '\n' {
		start++
	}
	if start >= len(r) {
		return ""
	}
	return strings.TrimSpace(string(r[start:]))
}

func firstHeading(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

// ChunkDocument режет страницы одного документа и присваивает стабильные id.
func ChunkDocument(doc, docID string, pages []Page, size, overlap int) []Chunk {
	var chunks []Chunk
	ordinal := 0
	for _, page := range pages {
		text := NormalizeText(page.Text)
		if text == "" {
			continue
		}
		heading := firstHeading(text)
		if page.Section != "" {
			heading = page.Section
		}
		for _, piece := range ChunkText(text, size, overlap) {
			chunks = append(chunks, Chunk{
				ID:      fmt.Sprintf("%s:%04d", docID, ordinal),
				Doc:     doc,
				Page:    page.Number,
				Heading: heading,
				Section: heading,
				Ordinal: ordinal,
				Text:    piece,
			})
			ordinal++
		}
	}
	return chunks
}
