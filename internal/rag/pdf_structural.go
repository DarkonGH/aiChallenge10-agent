package rag

import (
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// pdfSectionDetails is like pdfSections but also returns the heading details
// (title, path, page) so structural chunking can split a page at headings.
func pdfSectionDetails(path string) (map[int]string, map[int][]pdfHeading, error) {
	bin, err := exec.LookPath("pdftohtml")
	if err != nil {
		return nil, nil, fmt.Errorf("pdftohtml не найден")
	}
	dir, err := os.MkdirTemp("", "goagent-rag-pdf-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)

	base := filepath.Join(dir, "document")
	cmd := exec.Command(bin, "-xml", "-hidden", "-i", "-q", path, base)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, nil, fmt.Errorf("pdftohtml: %w: %s", err, strings.TrimSpace(string(out)))
	}
	data, err := os.ReadFile(base + ".xml")
	if err != nil {
		return nil, nil, err
	}
	var doc pdfDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("pdftohtml xml: %w", err)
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

	byPage := map[int][]pdfHeading{}
	seenTitle := ""
	for _, h := range heads {
		if h.Level == 0 {
			normalized := normalizePDFTitle(h.Title)
			if seenTitle == "" {
				seenTitle = normalized
			} else if normalized == seenTitle {
				continue
			}
		}
		byPage[h.Page] = append(byPage[h.Page], h)
	}

	sections := map[int]string{}
	details := map[int][]pdfHeading{}
	var stack []pdfHeading
	current := ""
	for _, page := range doc.Pages {
		first := ""
		for _, h := range byPage[page.Number] {
			stack = pushHeading(stack, h)
			h.Path = sectionPath(stack)
			details[page.Number] = append(details[page.Number], h)
			if first == "" && h.Level > 0 {
				first = h.Path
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
	return sections, details, nil
}

// splitPageByHeadings splits the page text at the heading lines detected by
// pdftohtml. Lines that do not match a heading remain in the surrounding
// section, so prose and tables are not lost.
func splitPageByHeadings(page Page, heads []pdfHeading, prefixSection string) []Page {
	if len(heads) == 0 {
		return []Page{page}
	}
	lines := strings.Split(page.Text, "\n")
	type marker struct {
		idx  int
		path string
	}
	var markers []marker
	used := map[int]bool{}
	for _, h := range heads {
		norm := normalizePDFTitle(h.Title)
		if norm == "" {
			continue
		}
		for i, line := range lines {
			if used[i] {
				continue
			}
			if normalizePDFTitle(strings.TrimSpace(line)) == norm {
				markers = append(markers, marker{idx: i, path: h.Path})
				used[i] = true
				break
			}
		}
	}
	if len(markers) == 0 {
		return []Page{page}
	}
	sort.SliceStable(markers, func(i, j int) bool { return markers[i].idx < markers[j].idx })

	var out []Page
	start := 0
	current := prefixSection
	if current == "" {
		current = page.Section
	}
	for _, m := range markers {
		if m.idx > start {
			text := NormalizeText(strings.Join(lines[start:m.idx], "\n"))
			if text != "" {
				out = append(out, Page{Number: page.Number, Text: text, Section: current})
			}
		}
		if strings.TrimSpace(m.path) != "" {
			current = m.path
		}
		start = m.idx
	}
	if start < len(lines) {
		text := NormalizeText(strings.Join(lines[start:], "\n"))
		if text != "" {
			out = append(out, Page{Number: page.Number, Text: text, Section: current})
		}
	}
	if len(out) == 0 {
		return []Page{page}
	}
	return out
}
