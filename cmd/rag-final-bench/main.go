// Command rag-final-bench runs the day-23 final comparison:
// vector, vector+filter, hybrid, hybrid+rewrite and hybrid+rewrite+filter
// on the 10 control questions and both Day-21 indexes.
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
	ID    int  `json:"id"`
	Hit   bool `json:"hit"`
	Loose bool `json:"loose"`
	Junk  int  `json:"junk"`
	Rank  int  `json:"rank"`
}

type variantReport struct {
	Index     string            `json:"index"`
	Variant   string            `json:"variant"`
	Mode      string            `json:"mode"`
	Rewrite   bool              `json:"rewrite"`
	MinScore  float64           `json:"min_score,omitempty"`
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
	Variants    []variantReport `json:"variants"`
}

type variant struct {
	name     string
	mode     string
	rewrite  bool
	minScore float64
}

func main() {
	log.SetFlags(0)
	questionsPath := flag.String("questions", "testdata/day22-questions.json", "JSON с контрольными вопросами")
	rewritesPath := flag.String("rewrites", "testdata/day23-rewrites.json", "кэш переформулировок")
	structuralPath := flag.String("structural", indexPath("accumul-structural.json"), "structural-индекс")
	fixedPath := flag.String("fixed", indexPath("accumul-fixed.json"), "fixed-индекс")
	topK := flag.Int("top-k", 5, "сколько чанков оставить в контексте")
	topBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов брать до фильтра/слияния")
	minScores := flag.String("min-scores", "0.45,0.50,0.55,0.60,0.63", "пороги filter через запятую")
	outPath := flag.String("out", "/tmp/rag-final-bench.json", "куда сохранить JSON-отчёт")
	details := flag.Bool("details", false, "печатать метрики по каждому вопросу")
	flag.Parse()

	questions, err := loadQuestions(*questionsPath)
	if err != nil {
		log.Fatalf("rag-final-bench: %v", err)
	}
	rewrites, err := loadRewrites(*rewritesPath)
	if err != nil {
		log.Fatalf("rag-final-bench: %v", err)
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

	variants := []variant{
		{name: "vector", mode: "vector"},
		{name: "vector+filter", mode: "filter", minScore: rag.DefaultMinScore},
		{name: "hybrid", mode: "hybrid"},
	}
	for _, raw := range strings.Split(*minScores, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		ms, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			log.Fatalf("rag-final-bench: min-score %q: %v", raw, err)
		}
		variants = append(variants,
			variant{name: "hybrid+filter", mode: "hybrid+filter", minScore: ms},
			variant{name: "hybrid+rewrite+filter", mode: "hybrid+filter", rewrite: true, minScore: ms},
		)
	}
	variants = append(variants,
		variant{name: "hybrid+rewrite", mode: "hybrid", rewrite: true},
	)

	ctx := context.Background()
	rep := report{
		GeneratedAt: time.Now().Format(time.RFC3339),
		TopK:        *topK,
		TopKBefore:  *topBefore,
	}
	fmt.Printf("вопросов: %d · top-k=%d · кандидатов=%d\n\n", len(questions), *topK, *topBefore)
	fmt.Printf("%-12s %-26s %-7s %-8s %-8s %-7s %-7s\n",
		"индекс", "вариант", "hit@5", "loose@5", "junk@5", "MRR", "")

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
			log.Fatalf("rag-final-bench: %s: %v", spec.name, err)
		}
		if idx == nil {
			fmt.Printf("%-12s индекс не найден: %s\n", spec.name, spec.path)
			continue
		}
		for _, v := range variants {
			hits := make([][]rag.Hit, len(questions))
			for i, q := range questions {
				query := q.Question
				if v.rewrite {
					query = rewrites[q.ID].Query
					if query == "" {
						log.Fatalf("rag-final-bench: нет rewrite для Q%d", q.ID)
					}
				}
				switch v.mode {
				case "filter":
					hits[i], _, err = rag.SearchFiltered(ctx, idx, query, *topBefore, *topK, v.minScore)
				case "hybrid":
					hits[i], _, err = rag.SearchHybrid(ctx, idx, query, *topBefore, *topK)
				case "hybrid+filter":
					hits[i], _, err = rag.SearchHybridFiltered(ctx, idx, query, *topBefore, *topK, v.minScore)
				default:
					hits[i], err = rag.Search(ctx, idx, query, *topK)
				}
				if err != nil {
					log.Fatalf("rag-final-bench: %s %s Q%d: %v", spec.name, v.name, q.ID, err)
				}
			}
			vr := evaluate(spec.name, v, questions, hits)
			rep.Variants = append(rep.Variants, vr)
			printVariant(vr)
			if *details {
				printDetails(vr)
			}
		}
		fmt.Println()
	}

	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		log.Fatalf("rag-final-bench: %v", err)
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		log.Fatalf("rag-final-bench: %v", err)
	}
	fmt.Printf("отчёт: %s\n", *outPath)
}

func evaluate(index string, v variant, questions []question, hits [][]rag.Hit) variantReport {
	vr := variantReport{
		Index:    index,
		Variant:  v.name,
		Mode:     v.mode,
		Rewrite:  v.rewrite,
		MinScore: v.minScore,
	}
	var mrr float64
	for i, q := range questions {
		m := metricsFor(q, hits[i])
		vr.Questions = append(vr.Questions, m)
		if m.Hit {
			vr.Hit++
		}
		if m.Loose {
			vr.Loose++
		}
		vr.Junk += m.Junk
		if m.Rank > 0 {
			mrr += 1 / float64(m.Rank)
		}
	}
	if len(questions) > 0 {
		vr.MRR = mrr / float64(len(questions))
	}
	return vr
}

func metricsFor(q question, hits []rag.Hit) questionMetrics {
	m := questionMetrics{ID: q.ID}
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
	name := v.Variant
	if v.MinScore > 0 && (v.Mode == "filter" || v.Mode == "hybrid+filter") {
		name = fmt.Sprintf("%s @%.2f", name, v.MinScore)
	}
	fmt.Printf("%-12s %-26s %-7s %-8s %-8d %-7.3f\n",
		v.Index, name,
		fmt.Sprintf("%d/%d", v.Hit, len(v.Questions)),
		fmt.Sprintf("%d/%d", v.Loose, len(v.Questions)),
		v.Junk, v.MRR)
}

func printDetails(v variantReport) {
	for _, q := range v.Questions {
		status := "OK"
		if !q.Hit {
			status = "MISS"
		}
		fmt.Printf("  Q%-2d %-4s rank=%-2d loose=%-5v junk=%d\n", q.ID, status, q.Rank, q.Loose, q.Junk)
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
