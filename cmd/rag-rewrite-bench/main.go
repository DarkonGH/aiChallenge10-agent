// Command rag-rewrite-bench compares retrieval on the original question and on
// the model's rewritten search query.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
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
	ID       int    `json:"id"`
	Question string `json:"question"`
	Hit      bool   `json:"hit"`
	Loose    bool   `json:"loose"`
	Junk     int    `json:"junk"`
	Rank     int    `json:"rank"`
}

type variantReport struct {
	Index     string            `json:"index"`
	Mode      string            `json:"mode"`
	Query     string            `json:"query"` // original | rewritten
	Hit       int               `json:"hit"`
	Loose     int               `json:"loose"`
	Junk      int               `json:"junk"`
	MRR       float64           `json:"mrr"`
	Questions []questionMetrics `json:"questions,omitempty"`
}

type report struct {
	GeneratedAt string          `json:"generated_at"`
	TopK        int             `json:"top_k"`
	TopKBefore  int             `json:"top_k_before"`
	MinScore    float64         `json:"min_score,omitempty"`
	Variants    []variantReport `json:"variants"`
}

func main() {
	log.SetFlags(0)
	questionsPath := flag.String("questions", "testdata/day22-questions.json", "JSON с контрольными вопросами")
	rewritesPath := flag.String("rewrites", "testdata/day23-rewrites.json", "кэш переформулировок")
	structuralPath := flag.String("structural", indexPath("accumul-structural.json"), "structural-индекс")
	fixedPath := flag.String("fixed", indexPath("accumul-fixed.json"), "fixed-индекс")
	topK := flag.Int("top-k", 5, "сколько чанков оставить в контексте")
	topBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов брать для hybrid/filter")
	minScore := flag.Float64("min-score", rag.DefaultMinScore, "порог для mode=filter")
	outPath := flag.String("out", "/tmp/rag-rewrite-bench.json", "куда сохранить JSON-отчёт")
	details := flag.Bool("details", false, "печатать метрики по каждому вопросу")
	flag.Parse()

	questions, err := loadQuestions(*questionsPath)
	if err != nil {
		log.Fatalf("rag-rewrite-bench: %v", err)
	}
	rewrites, err := loadRewrites(*rewritesPath)
	if err != nil {
		log.Fatalf("rag-rewrite-bench: %v", err)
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
		MinScore:    *minScore,
	}

	fmt.Printf("вопросов: %d · top-k=%d · кандидатов=%d · min_score=%.2f\n\n",
		len(questions), *topK, *topBefore, *minScore)
	fmt.Printf("%-12s %-8s %-11s %-7s %-8s %-8s %-7s %-7s\n",
		"индекс", "режим", "запрос", "hit@5", "loose@5", "junk@5", "MRR", "")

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
			log.Fatalf("rag-rewrite-bench: %s: %v", spec.name, err)
		}
		if idx == nil {
			fmt.Printf("%-12s индекс не найден: %s\n", spec.name, spec.path)
			continue
		}
		for _, mode := range []string{"vector", "hybrid", "filter"} {
			for _, variant := range []string{"original", "rewritten"} {
				hits := make([][]rag.Hit, len(questions))
				for i, q := range questions {
					query := q.Question
					if variant == "rewritten" {
						query = rewrites[q.ID].Query
						if query == "" {
							log.Fatalf("rag-rewrite-bench: нет rewrite для Q%d", q.ID)
						}
					}
					switch mode {
					case "hybrid":
						hits[i], _, err = rag.SearchHybrid(ctx, idx, query, *topBefore, *topK)
					case "filter":
						hits[i], _, err = rag.SearchFiltered(ctx, idx, query, *topBefore, *topK, *minScore)
					default:
						hits[i], err = rag.Search(ctx, idx, query, *topK)
					}
					if err != nil {
						log.Fatalf("rag-rewrite-bench: %s Q%d %s %s: %v", spec.name, q.ID, mode, variant, err)
					}
				}
				v := evaluate(spec.name, mode, variant, questions, hits)
				rep.Variants = append(rep.Variants, v)
				printVariant(v)
				if *details {
					printDetails(v, rewrites)
				}
			}
		}
		fmt.Println()
	}

	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		log.Fatalf("rag-rewrite-bench: %v", err)
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		log.Fatalf("rag-rewrite-bench: %v", err)
	}
	fmt.Printf("отчёт: %s\n", *outPath)
}

func evaluate(index, mode, variant string, questions []question, hits [][]rag.Hit) variantReport {
	v := variantReport{Index: index, Mode: mode, Query: variant}
	var mrr float64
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
		if m.Rank > 0 {
			mrr += 1 / float64(m.Rank)
		}
	}
	if len(questions) > 0 {
		v.MRR = mrr / float64(len(questions))
	}
	return v
}

func metricsFor(q question, hits []rag.Hit) questionMetrics {
	m := questionMetrics{ID: q.ID, Question: q.Question}
	for i, hit := range hits {
		if containsAll(hit.Text, q.Expected) {
			m.Hit = true
			if m.Rank == 0 {
				m.Rank = i + 1
			}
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
	fmt.Printf("%-12s %-8s %-11s %-7s %-8s %-8d %-7.3f\n",
		v.Index, v.Mode, v.Query,
		fmt.Sprintf("%d/%d", v.Hit, len(v.Questions)),
		fmt.Sprintf("%d/%d", v.Loose, len(v.Questions)),
		v.Junk, v.MRR)
}

func printDetails(v variantReport, rewrites map[int]rag.Rewrite) {
	for _, q := range v.Questions {
		status := "OK"
		if !q.Hit {
			status = "MISS"
		}
		fmt.Printf("  Q%-2d %-4s rank=%-2d loose=%-5v junk=%d\n", q.ID, status, q.Rank, q.Loose, q.Junk)
		if v.Query == "rewritten" {
			fmt.Printf("       %s\n", rewrites[q.ID].Query)
		}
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

func loadRewrites(path string) (map[int]rag.Rewrite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []rag.Rewrite
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	out := make(map[int]rag.Rewrite, len(entries))
	for _, e := range entries {
		out[e.ID] = e
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("нет переформулировок в %s", path)
	}
	return out, nil
}

func indexPath(name string) string {
	return filepath.Join(filepath.Dir(rag.DefaultIndexPath()), name)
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
