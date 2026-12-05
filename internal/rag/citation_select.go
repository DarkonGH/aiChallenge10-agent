package rag

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// SelectQuotesForAnswer maps each [n] marker to the retrieved quote that best
// supports the sentence around it. The model can call rag_search more than
// once, and marker numbers from different calls collide: [1] in the answer may
// refer to the first search while the app used to append citations from the
// last one. Sentence-level matching against every quote of the turn fixes that
// without letting the model choose an unrelated chunk.
func SelectQuotesForAnswer(answer string, quotes []Quote) map[int]Quote {
	selected := map[int]Quote{}
	if len(quotes) == 0 || !HasCitationMarkers(answer) {
		return selected
	}

	// One quote per chunk is enough; repeated searches often return the same
	// chunk with a differently selected excerpt.
	unique := make([]Quote, 0, len(quotes))
	seen := map[string]bool{}
	for _, q := range quotes {
		id := q.ChunkID
		if id == "" {
			id = q.Source
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, q)
	}

	type candidate struct {
		quote  Quote
		tokens map[string]bool
	}
	cands := make([]candidate, 0, len(unique))
	df := map[string]int{}
	for _, q := range unique {
		tokens := map[string]bool{}
		for _, term := range tokenize(q.Text) {
			tokens[term] = true
		}
		for term := range tokens {
			df[term]++
		}
		cands = append(cands, candidate{quote: q, tokens: tokens})
	}

	bestScore := map[int]float64{}
	for _, line := range strings.Split(answer, "\n") {
		for _, m := range citationMarkerRE.FindAllStringSubmatchIndex(line, -1) {
			n := 0
			if _, err := fmt.Sscanf(line[m[2]:m[3]], "%d", &n); err != nil || n < 1 {
				continue
			}
			// A marker is normally introduced at the claim it supports. A
			// repeated [3] in a summary sentence should not override the
			// specific first occurrence.
			if _, ok := selected[n]; ok {
				continue
			}
			segment := sentenceBefore(line, m[0])
			terms := uniqueTerms(tokenize(segment), len(unique))
			if len(terms) == 0 {
				continue
			}
			for _, cand := range cands {
				score := 0.0
				for term := range terms {
					// Russian inflection changes the suffix: «заряде» vs
					// «перезаряде», «вентиляции» vs «вентилировать». Match a
					// shared stem, then weight the candidate's token by how
					// rare it is among the retrieved quotes.
					best := 0.0
					for candTerm := range cand.tokens {
						if !termMatch(term, candTerm) {
							continue
						}
						w := 1 + math.Log(float64(len(unique)+1)/float64(df[candTerm]+1))
						if isNumber(term) {
							w += 2
						}
						if w > best {
							best = w
						}
					}
					score += best
				}
				if score > bestScore[n] {
					bestScore[n] = score
					selected[n] = cand.quote
				}
			}
		}
	}
	return selected
}

// FormatCitationMap renders selected markers in numeric order. Numbers keep
// their original meaning from the answer; no renumbering happens here.
// CompactCitationMap renumbers only the markers that survived selection:
// [1], [3] become [1], [2], and the same numbers are rewritten in the answer.
// A source list with a hole looks like a lost citation even when it is not.
func CompactCitationMap(answer string, selected map[int]Quote) (string, map[int]Quote) {
	if len(selected) == 0 {
		return answer, selected
	}
	nums := make([]int, 0, len(selected))
	for n := range selected {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	oldToNew := map[int]int{}
	compact := make(map[int]Quote, len(selected))
	chunkToNew := map[string]int{}
	for _, old := range nums {
		q := selected[old]
		key := q.ChunkID
		if key == "" {
			key = q.Source + "\x00" + q.Text
		}
		if next, ok := chunkToNew[key]; ok {
			// Two markers can point at the same chunk: keep one quote and
			// make both markers refer to it.
			oldToNew[old] = next
			continue
		}
		next := len(compact) + 1
		chunkToNew[key] = next
		oldToNew[old] = next
		compact[next] = q
	}
	answer = citationMarkerRE.ReplaceAllStringFunc(answer, func(marker string) string {
		n, err := strconv.Atoi(marker[1 : len(marker)-1])
		if err != nil {
			return marker
		}
		if next, ok := oldToNew[n]; ok {
			return fmt.Sprintf("[%d]", next)
		}
		return marker
	})
	for n := range compact {
		token := fmt.Sprintf("[%d]", n)
		answer = strings.ReplaceAll(answer, token+token, token)
		// The model often writes "[1], [1]" after merging two facts from the
		// same chunk; one marker is enough at the end of the sentence.
		for _, sep := range []string{", ", " ", "; ", " / ", " - ", " – "} {
			answer = strings.ReplaceAll(answer, token+sep+token, token)
		}
	}
	return answer, compact
}

func FormatCitationMap(selected map[int]Quote) string {
	if len(selected) == 0 {
		return ""
	}
	nums := make([]int, 0, len(selected))
	for n := range selected {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	var b strings.Builder
	b.WriteString("Источники и цитаты:\n")
	for _, n := range nums {
		q := selected[n]
		fmt.Fprintf(&b, "[%d] «%s» (%s)\n", n, oneLine(q.Text, 120), quoteMeta(q))
	}
	return strings.TrimSpace(b.String())
}

func sentenceBefore(line string, pos int) string {
	if pos <= 0 {
		return ""
	}
	if pos > len(line) {
		pos = len(line)
	}
	start := 0
	for i := pos - 1; i >= 0; i-- {
		if line[i] == '.' || line[i] == '!' || line[i] == '?' || line[i] == ';' {
			start = i + 1
			break
		}
	}
	// A line can contain several facts, each with its own marker:
	// "... [4], а также ... [5]". For [5], only the text after [4] is its
	// claim; otherwise the first fact's words dominate the match.
	if idx := strings.LastIndex(line[:pos], "]"); idx >= 0 && idx+1 > start {
		start = idx + 1
	}
	seg := strings.TrimSpace(line[start:pos])
	if len(tokenize(seg)) < 2 {
		seg = strings.TrimSpace(line[:pos])
	}
	return strings.TrimLeft(seg, "-—•* \t")
}

func uniqueTerms(terms []string, total int) map[string]bool {
	out := map[string]bool{}
	for _, term := range terms {
		if (len([]rune(term)) < 2 && !isNumber(term)) || stopTerm(term) {
			continue
		}
		out[term] = true
	}
	return out
}

func termMatch(a, b string) bool {
	if a == b {
		return true
	}
	ar, br := []rune(a), []rune(b)
	if len(ar) < 4 || len(br) < 4 {
		return false
	}
	// Compare a short stem rather than full words: the corpus has
	// «заряде/перезаряде», «водород/водорода», «вентиляции/вентилировать».
	stem := 4
	if len(ar) < stem {
		stem = len(ar)
	}
	if len(br) < stem {
		stem = len(br)
	}
	if string(ar[:stem]) == string(br[:stem]) {
		return true
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}

func stopTerm(term string) bool {
	switch term {
	case "и", "в", "во", "на", "с", "со", "по", "для", "что", "это", "как",
		"не", "ни", "или", "при", "из", "к", "ко", "у", "о", "об", "от",
		"до", "за", "их", "его", "она", "они", "а", "но", "же", "бы", "ли",
		"то", "все", "так", "там", "этот", "эта", "эти", "которые", "который",
		"которая", "является", "может", "быть", "есть", "также", "только",
		"более", "менее", "очень", "надо", "нужно", "следует", "после",
		"перед", "через", "между", "когда", "где", "чем", "того", "этом":
		return true
	default:
		return false
	}
}

func isNumber(term string) bool {
	if term == "" {
		return false
	}
	for _, r := range term {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
