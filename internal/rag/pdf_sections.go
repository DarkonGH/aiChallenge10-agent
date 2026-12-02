package rag

import (
	"encoding/xml"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// pdfFont is one fontspec from pdftohtml: id -> size.
type pdfFont struct {
	ID   int     `xml:"id,attr"`
	Size float64 `xml:"size,attr"`
}

// pdfText is one positioned text span. Inner keeps <b> so headings can be
// distinguished from body text even when the font size is the same.
type pdfText struct {
	Top    float64 `xml:"top,attr"`
	Left   float64 `xml:"left,attr"`
	Width  float64 `xml:"width,attr"`
	Height float64 `xml:"height,attr"`
	Font   int     `xml:"font,attr"`
	Inner  string  `xml:",innerxml"`
}

type pdfPage struct {
	Number int       `xml:"number,attr"`
	Fonts  []pdfFont `xml:"fontspec"`
	Texts  []pdfText `xml:"text"`
}

type pdfDoc struct {
	Pages []pdfPage `xml:"page"`
}

type pdfLine struct {
	Top   float64
	Left  float64
	Size  float64
	Bold  bool
	Spans int
	Text  string
}

type pdfHeading struct {
	Page  int
	Top   float64
	Level int
	Title string
	Path  string
}

var numberedHeading = regexp.MustCompile(`^(\d+(?:\.\d+)*)[.)]?\s+(.+)$`)
var tagRE = regexp.MustCompile(`<[^>]+>`)

// pdfSections parses pdftohtml XML and returns the section path for each page.
// If pdftohtml is unavailable, the caller falls back to plain text heuristics.
func pdfSections(path string) (map[int]string, error) {
	bin, err := exec.LookPath("pdftohtml")
	if err != nil {
		return nil, fmt.Errorf("pdftohtml не найден")
	}
	dir, err := os.MkdirTemp("", "goagent-rag-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	base := filepath.Join(dir, "document")
	cmd := exec.Command(bin, "-xml", "-hidden", "-i", "-q", path, base)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("pdftohtml: %w: %s", err, strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(base + ".xml")
	if err != nil {
		return nil, err
	}
	var doc pdfDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("pdftohtml xml: %w", err)
	}

	var heads []pdfHeading
	for _, page := range doc.Pages {
		fontSizes := map[int]float64{}
		for _, f := range page.Fonts {
			fontSizes[f.ID] = f.Size
		}
		lines := groupPDFLines(page.Texts, fontSizes)
		body := bodyFontSize(lines)
		for _, line := range lines {
			level, ok := headingLevel(line, body)
			if !ok {
				continue
			}
			heads = append(heads, pdfHeading{
				Page: page.Number, Top: line.Top, Level: level, Title: line.Text,
			})
		}
	}
	sort.SliceStable(heads, func(i, j int) bool {
		if heads[i].Page != heads[j].Page {
			return heads[i].Page < heads[j].Page
		}
		return heads[i].Top < heads[j].Top
	})

	sections := map[int]string{}
	var stack []pdfHeading
	current := ""
	byPage := map[int][]pdfHeading{}
	seenTitle := ""
	for _, h := range heads {
		if h.Level == 0 {
			normalized := normalizePDFTitle(h.Title)
			if seenTitle == "" {
				seenTitle = normalized
			} else if normalized == seenTitle {
				// PDFs often repeat the document title in the page header.
				// Do not let it reset the section stack on every page.
				continue
			}
		}
		byPage[h.Page] = append(byPage[h.Page], h)
	}
	for _, page := range doc.Pages {
		first := ""
		for _, h := range byPage[page.Number] {
			stack = pushHeading(stack, h)
			if first == "" && h.Level > 0 {
				first = sectionPath(stack)
			}
		}
		if first == "" {
			first = sectionPath(stack)
		}
		if first == "" {
			first = current
		}
		sections[page.Number] = first
		current = sectionPath(stack)
	}
	return sections, nil
}

func groupPDFLines(texts []pdfText, fonts map[int]float64) []pdfLine {
	sorted := append([]pdfText(nil), texts...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Top != sorted[j].Top {
			return sorted[i].Top < sorted[j].Top
		}
		return sorted[i].Left < sorted[j].Left
	})
	var lines []pdfLine
	for _, t := range sorted {
		text := cleanPDFText(t.Inner)
		if text == "" {
			continue
		}
		size := fonts[t.Font]
		bold := strings.Contains(strings.ToLower(t.Inner), "<b")
		if len(lines) == 0 || t.Top-lines[len(lines)-1].Top > 3 {
			lines = append(lines, pdfLine{Top: t.Top, Left: t.Left, Size: size, Bold: bold, Spans: 1, Text: text})
			continue
		}
		line := &lines[len(lines)-1]
		if size > line.Size {
			line.Size = size
		}
		line.Bold = line.Bold || bold
		line.Spans++
		if line.Text != "" && text != "" {
			line.Text += " "
		}
		line.Text += text
	}
	for i := range lines {
		lines[i].Text = strings.Join(strings.Fields(lines[i].Text), " ")
	}
	return lines
}

func cleanPDFText(inner string) string {
	return strings.TrimSpace(html.UnescapeString(tagRE.ReplaceAllString(inner, "")))
}

func bodyFontSize(lines []pdfLine) float64 {
	counts := map[float64]int{}
	best, bestCount := 0.0, 0
	for _, line := range lines {
		if line.Bold || line.Size <= 0 || len([]rune(line.Text)) < 20 {
			continue
		}
		counts[line.Size]++
		if counts[line.Size] > bestCount {
			best, bestCount = line.Size, counts[line.Size]
		}
	}
	if best == 0 {
		return 0
	}
	return best
}

func isUnnumberedHeading(text string) bool {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) == 0 || len(runes) > 80 {
		return false
	}
	lower := strings.ToLower(text)
	for _, prefix := range []string{"рис.", "рис ", "таблица", "table", "figure", "fig.", "источник", "примечание"} {
		if strings.HasPrefix(lower, prefix) {
			return false
		}
	}
	if strings.ContainsAny(string(runes[len(runes)-1]), ".,;:!?") {
		return false
	}
	return unicode.IsUpper(runes[0])
}

func headingLevel(line pdfLine, body float64) (int, bool) {
	text := strings.TrimSpace(line.Text)
	if text == "" || line.Spans > 4 || len([]rune(text)) > 160 {
		return 0, false
	}
	if m := numberedHeading.FindStringSubmatch(text); m != nil {
		if !line.Bold || line.Spans > 2 || (body > 0 && line.Size < body-0.5) {
			return 0, false
		}
		level := strings.Count(m[1], ".") + 1
		return level, true
	}
	if line.Bold && (body == 0 || line.Size >= body-0.5) && isUnnumberedHeading(text) {
		return 0, true
	}
	return 0, false
}

func pushHeading(stack []pdfHeading, h pdfHeading) []pdfHeading {
	if h.Level == 0 {
		return []pdfHeading{h}
	}
	for len(stack) > 0 && stack[len(stack)-1].Level >= h.Level {
		stack = stack[:len(stack)-1]
	}
	return append(stack, h)
}

func sectionPath(stack []pdfHeading) string {
	var parts []string
	for _, h := range stack {
		if h.Level > 0 && strings.TrimSpace(h.Title) != "" {
			parts = append(parts, h.Title)
		}
	}
	return strings.Join(parts, " → ")
}

func normalizePDFTitle(title string) string {
	return strings.ToLower(strings.Join(strings.Fields(title), " "))
}

func formatPDFFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
