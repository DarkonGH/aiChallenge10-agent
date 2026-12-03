// Command rag-bench compares retrieval variants on a fixed question set.
//
// Stage 1 of day 23: vector search vs vector search followed by a similarity
// filter. It measures whether the needed chunk stays in top-k and how much
// irrelevant context remains.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/rag"
)

type question struct {
	ID       int      `json:"id"`
	Question string   `json:"question"`
	Expected []string `json:"expected"`
	Section  string   `json:"section"`
	Source   string   `json:"source"`
}

type questionMetrics struct {
	ID       int      `json:"id"`
	Question string   `json:"question"`
	Hit      bool     `json:"hit"`
	Loose    bool     `json:"loose"`
	Junk     int      `json:"junk"`
	Sections []string `json:"sections,omitempty"`
}

type variantReport struct {
	Index      string            `json:"index"`
	Mode       string            `json:"mode"`
	MinScore   float64           `json:"min_score,omitempty"`
	TopKBefore int               `json:"top_k_before"`
	TopKAfter  int               `json:"top_k_after"`
	Hit        int               `json:"hit"`
	Loose      int               `json:"loose"`
	Junk       int               `json:"junk"`
	AvgJunk    float64           `json:"avg_junk"`
	Dropped    int               `json:"dropped"`
	Questions  []questionMetrics `json:"questions,omitempty"`
}

type report struct {
	GeneratedAt string          `json:"generated_at"`
	TopK        int             `json:"top_k"`
	TopKBefore  int             `json:"top_k_before"`
	Variants    []variantReport `json:"variants"`
}

func main() {
	log.SetFlags(0)
	questionsPath := flag.String("questions", "testdata/day22-questions.json", "JSON с контрольными вопросами")
	structuralPath := flag.String("structural", indexPath("accumul-structural.json"), "structural-индекс")
	fixedPath := flag.String("fixed", indexPath("accumul-fixed.json"), "fixed-индекс")
	topK := flag.Int("top-k", 5, "сколько чанков оставить в контексте")
	topBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов брать до фильтра")
	minScores := flag.String("min-scores", "0.45,0.50,0.55,0.60", "пороги similarity через запятую")
	outPath := flag.String("out", "/tmp/rag-filter-bench.json", "куда сохранить JSON-отчёт")
	details := flag.Bool("details", false, "печатать метрики по каждому вопросу")
	flag.Parse()

	questions, err := loadQuestions(*questionsPath)
	if err != nil {
		log.Fatalf("rag-bench: %v", err)
	}
	thresholds, err := parseThresholds(*minScores)
	if err != nil {
		log.Fatalf("rag-bench: %v", err)
	}
	if *topK <= 0 {
		*topK = 5
	}
	if *topBefore <= 0 {
		*topBefore = rag.DefaultTopKBefore
	}
	if *topBefore < *topK {
		*topBefore = *topK
	}

	ctx := context.Background()
	rep := report{
		GeneratedAt: time.Now().Format(time.RFC3339),
		TopK:        *topK,
		TopKBefore:  *topBefore,
	}

	fmt.Printf("вопросов: %d · top-k=%d · кандидатов до фильтра=%d\n\n", len(questions), *topK, *topBefore)
	fmt.Printf("%-22s %-8s %-7s %-8s %-8s %-8s %-8s\n", "индекс", "режим", "порог", "hit@5", "loose@5", "junk@5", "отброшено")

	specs := []struct {
		name string
		path string
	}{
		{"structural", *structuralPath},
		{"fixed", *fixedPath},
	}
	for _, spec := range specs {
		idx, err := rag.Load(spec.path)
		if err != nil {
			log.Fatalf("rag-bench: %s: %v", spec.name, err)
		}
		if idx == nil {
			fmt.Printf("%-22s индекс не найден: %s\n", spec.name, spec.path)
			continue
		}

		candidates := make([][]rag.Hit, len(questions))
		for i, q := range questions {
			hits, err := rag.Search(ctx, idx, q.Question, *topBefore)
			if err != nil {
				log.Fatalf("rag-bench: %s Q%d: %v", spec.name, q.ID, err)
			}
			candidates[i] = hits
		}

		vectorHits := make([][]rag.Hit, len(candidates))
		for i := range candidates {
			vectorHits[i] = limit(candidates[i], *topK)
		}
		vector := evaluate(spec.name, "vector", 0, *topBefore, *topK, questions, vectorHits)
		rep.Variants = append(rep.Variants, vector)
		printVariant(vector)
		if *details {
			printDetails(vector)
		}

		hybridHits := make([][]rag.Hit, len(questions))
		for i, q := range questions {
			hits, _, err := rag.SearchHybrid(ctx, idx, q.Question, *topBefore, *topK)
			if err != nil {
				log.Fatalf("rag-bench: %s Q%d hybrid: %v", spec.name, q.ID, err)
			}
			hybridHits[i] = hits
		}
		hybrid := evaluate(spec.name, "hybrid", 0, *topBefore, *topK, questions, hybridHits)
		rep.Variants = append(rep.Variants, hybrid)
		printVariant(hybrid)
		if *details {
			printDetails(hybrid)
		}

		for _, threshold := range thresholds {
			filtered := make([][]rag.Hit, len(questions))
			dropped := 0
			for i := range candidates {
				kept := rag.Filter(candidates[i], threshold)
				dropped += len(candidates[i]) - len(kept)
				filtered[i] = limit(kept, *topK)
			}
			v := evaluate(spec.name, "filter", threshold, *topBefore, *topK, questions, filtered)
			v.Dropped = dropped
			rep.Variants = append(rep.Variants, v)
			printVariant(v)
			if *details {
				printDetails(v)
			}
		}
		fmt.Println()
	}

	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		log.Fatalf("rag-bench: %v", err)
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		log.Fatalf("rag-bench: %v", err)
	}
	fmt.Printf("отчёт: %s\n", *outPath)
}

func evaluate(index, mode string, threshold float64, topBefore, topK int, questions []question, hits [][]rag.Hit) variantReport {
	v := variantReport{
		Index:      index,
		Mode:       mode,
		MinScore:   threshold,
		TopKBefore: topBefore,
		TopKAfter:  topK,
	}
	for i, q := range questions {
		m := metricsFor(q, hits[i])
		v.Questions = append(v.Questions, m)
		if m.Hit {
			v.Hit++
		}
		if m.Loose {
			v.Loose++
		}
		v.Junk += m.Junk
	}
	if len(questions) > 0 {
		v.AvgJunk = float64(v.Junk) / float64(len(questions))
	}
	return v
}

func metricsFor(q question, hits []rag.Hit) questionMetrics {
	m := questionMetrics{ID: q.ID, Question: q.Question}
	for _, hit := range hits {
		m.Sections = append(m.Sections, hit.Section)
		if containsAll(hit.Text, q.Expected) {
			m.Hit = true
		}
		if sameSection(hit.Section, q.Section) {
			m.Loose = true
		}
		if !containsAny(hit.Text, q.Expected) && !sameSection(hit.Section, q.Section) {
			m.Junk++
		}
	}
	return m
}

func printVariant(v variantReport) {
	threshold := "-"
	if v.MinScore > 0 {
		threshold = strconv.FormatFloat(v.MinScore, 'f', 2, 64)
	}
	fmt.Printf("%-22s %-8s %-7s %-8s %-8s %-8d %-8d\n",
		v.Index, v.Mode, threshold,
		fmt.Sprintf("%d/%d", v.Hit, len(v.Questions)),
		fmt.Sprintf("%d/%d", v.Loose, len(v.Questions)),
		v.Junk, v.Dropped)
}

func printDetails(v variantReport) {
	for _, q := range v.Questions {
		status := "OK"
		if !q.Hit {
			status = "MISS"
		}
		fmt.Printf("  Q%-2d %-4s hit=%-5v loose=%-5v junk=%d sections=%s\n",
			q.ID, status, q.Hit, q.Loose, q.Junk, strings.Join(q.Sections, " | "))
	}
}

func loadQuestions(path string) ([]question, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var qs []question
	if err := json.Unmarshal(data, &qs); err != nil {
		return nil, err
	}
	if len(qs) == 0 {
		return nil, fmt.Errorf("нет вопросов в %s", path)
	}
	return qs, nil
}

func parseThresholds(raw string) ([]float64, error) {
	var out []float64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, err := strconv.ParseFloat(part, 64)
		if err != nil {
			return nil, fmt.Errorf("порог %q: %w", part, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("нужен хотя бы один порог")
	}
	return out, nil
}

func indexPath(name string) string {
	return filepath.Join(filepath.Dir(rag.DefaultIndexPath()), name)
}

func limit(hits []rag.Hit, n int) []rag.Hit {
	if n <= 0 || len(hits) <= n {
		return hits
	}
	return hits[:n]
}

func containsAll(text string, terms []string) bool {
	if len(terms) == 0 {
		return false
	}
	norm := normalize(text)
	for _, term := range terms {
		if !strings.Contains(norm, normalize(term)) {
			return false
		}
	}
	return true
}

func containsAny(text string, terms []string) bool {
	norm := normalize(text)
	for _, term := range terms {
		if strings.Contains(norm, normalize(term)) {
			return true
		}
	}
	return false
}

func sameSection(a, b string) bool {
	a, b = normalize(a), normalize(b)
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.Contains(a, b) || strings.Contains(b, a)
}

func normalize(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "ё", "е"))
	s = strings.ReplaceAll(s, ",", ".")
	return strings.Join(strings.Fields(s), " ")
}
