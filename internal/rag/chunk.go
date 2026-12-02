package rag

import (
	"fmt"
	"regexp"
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

// mergeTinyChunks склеивает заголовок/короткий фрагмент с следующим чанком
// той же секции. Иначе структурный PDF даёт чанк из одного заголовка.
func mergeTinyChunks(chunks []Chunk, minRunes int) []Chunk {
	if minRunes <= 0 || len(chunks) < 2 {
		return chunks
	}
	out := make([]Chunk, 0, len(chunks))
	for i := 0; i < len(chunks); i++ {
		cur := chunks[i]
		if len([]rune(cur.Text)) < minRunes && i+1 < len(chunks) && chunks[i+1].Section == cur.Section {
			chunks[i+1].Text = strings.TrimSpace(cur.Text + "\n\n" + chunks[i+1].Text)
			continue
		}
		out = append(out, cur)
	}
	return out
}

// carryChunkOverlap добавляет хвост предыдущего чанка к следующему, если
// ChunkText не сделал этого сам. Для structural переносим только внутри
// одной секции; для fixed — через страницы и любые границы.
func carryChunkOverlap(chunks []Chunk, overlap int, sameSection bool) []Chunk {
	if overlap <= 0 || len(chunks) < 2 {
		return chunks
	}
	for i := 1; i < len(chunks); i++ {
		if sameSection && chunks[i].Section != chunks[i-1].Section {
			continue
		}
		tail := tailRunes(chunks[i-1].Text, overlap)
		if tail == "" || strings.HasPrefix(chunks[i].Text, tail) {
			continue
		}
		chunks[i].Text = strings.TrimSpace(tail + "\n" + chunks[i].Text)
	}
	return chunks
}

var markdownHeadingRE = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*\s*$`)
var logDateRE = regexp.MustCompile(`\b20\d{2}-\d{2}-\d{2}\b`)
var logLevelRE = regexp.MustCompile(`\b(ERROR|WARN|WARNING|INFO|DEBUG|TRACE)\b`)

// ChunkMarkdown splits a Markdown document by heading hierarchy.
func ChunkMarkdown(doc, docID, text string, size, overlap int, fallbackTitle string) []Chunk {
	text = NormalizeText(text)
	if text == "" {
		return nil
	}
	type heading struct {
		level int
		title string
	}
	var stack []heading
	current := fallbackTitle
	var chunks []Chunk
	ordinal := 0
	var body strings.Builder
	flush := func() {
		pieceText := NormalizeText(body.String())
		body.Reset()
		if pieceText == "" {
			return
		}
		section := current
		if section == "" {
			section = fallbackTitle
		}
		for _, piece := range ChunkText(pieceText, size, overlap) {
			chunks = append(chunks, Chunk{
				ID:      fmt.Sprintf("%s:%04d", docID, ordinal),
				Doc:     doc,
				Section: section,
				Heading: section,
				Ordinal: ordinal,
				Text:    piece,
			})
			ordinal++
		}
	}
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			body.WriteString(line)
			body.WriteString("\n")
			continue
		}
		if !inFence {
			if match := markdownHeadingRE.FindStringSubmatch(trimmed); match != nil {
				flush()
				level := len(match[1])
				for len(stack) > 0 && stack[len(stack)-1].level >= level {
					stack = stack[:len(stack)-1]
				}
				stack = append(stack, heading{level: level, title: strings.TrimSpace(match[2])})
				parts := make([]string, 0, len(stack))
				for _, h := range stack {
					parts = append(parts, h.title)
				}
				current = strings.Join(parts, " → ")
				continue
			}
		}
		body.WriteString(line)
		body.WriteString("\n")
	}
	flush()
	return chunks
}

// ChunkLog derives a section from a log chunk: date, severity, else title.
func ChunkLog(doc, docID, text string, size, overlap int, fallbackTitle string) []Chunk {
	chunks := ChunkDocument(doc, docID, []Page{{Number: 1, Text: text}}, size, overlap)
	for i := range chunks {
		section := logSection(chunks[i].Text, fallbackTitle)
		chunks[i].Section = section
		chunks[i].Heading = section
	}
	return chunks
}

func logSection(text, fallback string) string {
	if date := logDateRE.FindString(text); date != "" {
		return date
	}
	if level := logLevelRE.FindString(text); level != "" {
		return strings.ToUpper(level)
	}
	return fallback
}
