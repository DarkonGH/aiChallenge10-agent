package rag

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var citationMarkerRE = regexp.MustCompile(`\[(\d+)\]`)
var citationSpacePunctRE = regexp.MustCompile(`\s+([.,;:!?])`)

// HasCitationMarkers reports whether the model used [1], [2], ... references.
func HasCitationMarkers(text string) bool {
	return citationMarkerRE.MatchString(text)
}

// CitationNumbers returns the set of 1-based marker numbers used in text.
func CitationNumbers(text string) map[int]bool {
	out := map[int]bool{}
	for _, match := range citationMarkerRE.FindAllStringSubmatch(text, -1) {
		n, err := strconv.Atoi(match[1])
		if err != nil || n < 1 {
			continue
		}
		out[n] = true
	}
	return out
}

// StripCitationMarkers removes [1], [2] markers from answer text. Sources are
// appended as a separate block, so the answer itself stays clean.
func StripCitationMarkers(text string) string {
	text = citationMarkerRE.ReplaceAllString(text, "")
	text = citationSpacePunctRE.ReplaceAllString(text, "$1")
	text = strings.ReplaceAll(text, "  ", " ")
	return strings.TrimSpace(text)
}

// StripCitationBlock removes a source/citation block, whether it was appended
// by the app or produced by the model itself.
func StripCitationBlock(text string) string {
	for _, marker := range []string{"\nИсточники и цитаты:", "\nИсточники:", "\nЦитаты:"} {
		if idx := strings.Index(text, marker); idx >= 0 {
			text = text[:idx]
		}
	}
	return strings.TrimSpace(text)
}

// ExpandCitations replaces valid [N] markers with the matching quote. Invalid
// markers are left untouched: a wrong index must never silently point at a
// different chunk.
func ExpandCitations(answer string, quotes []Quote) string {
	if len(quotes) == 0 {
		return answer
	}
	return citationMarkerRE.ReplaceAllStringFunc(answer, func(marker string) string {
		n, err := strconv.Atoi(marker[1 : len(marker)-1])
		if err != nil || n < 1 || n > len(quotes) {
			return marker
		}
		q := quotes[n-1]
		ref := q.Source
		if q.Section != "" {
			ref += " · " + q.Section
		}
		if q.Page > 0 {
			ref += fmt.Sprintf(" · стр. %d", q.Page)
		}
		ref += " · chunk " + q.ChunkID
		return fmt.Sprintf(" (%s · «%s»)", ref, q.Text)
	})
}
