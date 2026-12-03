// Command rag-lex-bench compares vector, BM25 and hybrid retrieval on
// exact-token questions: function names, error strings and version numbers.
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
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Question string   `json:"question"`
	Expected []string `json:"expected"`
	Source   string   `json:"source,omitempty"`
}

type result struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Question   string   `json:"question"`
	Expected   []string `json:"expected"`
	Vector     int      `json:"vector_rank"`
	Lexical    int      `json:"lexical_rank"`
	Hybrid     int      `json:"hybrid_rank"`
	VectorTop  string   `json:"vector_top,omitempty"`
	LexicalTop string   `json:"lexical_top,omitempty"`
	HybridTop  string   `json:"hybrid_top,omitempty"`
}

type summary struct {
	VectorHit  int     `json:"vector_hit"`
	LexicalHit int     `json:"lexical_hit"`
	HybridHit  int     `json:"hybrid_hit"`
	VectorMRR  float64 `json:"vector_mrr"`
	LexicalMRR float64 `json:"lexical_mrr"`
	HybridMRR  float64 `json:"hybrid_mrr"`
}

type report struct {
	GeneratedAt string   `json:"generated_at"`
	Index       string   `json:"index"`
	TopK        int      `json:"top_k"`
	TopKBefore  int      `json:"top_k_before"`
	Summary     summary  `json:"summary"`
	Questions   []result `json:"questions"`
}

func main() {
	log.SetFlags(0)
	questionsPath := flag.String("questions", "testdata/day23-lexical-questions.json", "JSON с exact-token вопросами")
	indexPath := flag.String("index", filepath.Join(filepath.Dir(rag.DefaultIndexPath()), "code-hybrid.json"), "путь к индексу кода")
	topK := flag.Int("top-k", 5, "сколько результатов оценивать")
	topBefore := flag.Int("top-k-before", rag.DefaultTopKBefore, "сколько кандидатов брать до слияния")
	outPath := flag.String("out", "/tmp/rag-lex-bench.json", "куда сохранить JSON-отчёт")
	details := flag.Bool("details", false, "печатать top-5 каждого режима")
	flag.Parse()

	if *topK <= 0 {
		*topK = 5
	}
	if *topBefore <= 0 {
		*topBefore = rag.DefaultTopKBefore
	}
	if *topK > *topBefore {
		*topK = *topBefore
	}

	questions, err := loadQuestions(*questionsPath)
	if err != nil {
		log.Fatalf("rag-lex-bench: %v", err)
	}
	idx, err := rag.Load(*indexPath)
	if err != nil {
		log.Fatalf("rag-lex-bench: %v", err)
	}
	if idx == nil {
		log.Fatalf("rag-lex-bench: индекс не найден: %s", *indexPath)
	}

	ctx := context.Background()
	rep := report{
		GeneratedAt: time.Now().Format(time.RFC3339),
		Index:       *indexPath,
		TopK:        *topK,
		TopKBefore:  *topBefore,
	}

	fmt.Printf("индекс: %s · чанков: %d · вопросов: %d\n\n", *indexPath, len(idx.Chunks), len(questions))
	fmt.Printf("%-4s %-10s %-8s %-8s %-8s %s\n", "id", "kind", "vector", "lexical", "hybrid", "expected")

	for _, q := range questions {
		vectorHits, err := rag.Search(ctx, idx, q.Question, *topK)
		if err != nil {
			log.Fatalf("rag-lex-bench: %s vector: %v", q.ID, err)
		}
		lexicalHits, _, err := rag.SearchLexical(ctx, idx, q.Question, *topK)
		if err != nil {
			log.Fatalf("rag-lex-bench: %s lexical: %v", q.ID, err)
		}
		hybridHits, _, err := rag.SearchHybrid(ctx, idx, q.Question, *topBefore, *topK)
		if err != nil {
			log.Fatalf("rag-lex-bench: %s hybrid: %v", q.ID, err)
		}

		res := result{
			ID:         q.ID,
			Kind:       q.Kind,
			Question:   q.Question,
			Expected:   q.Expected,
			Vector:     firstRank(vectorHits, q.Expected),
			Lexical:    firstRank(lexicalHits, q.Expected),
			Hybrid:     firstRank(hybridHits, q.Expected),
			VectorTop:  topLabel(vectorHits),
			LexicalTop: topLabel(lexicalHits),
			HybridTop:  topLabel(hybridHits),
		}
		rep.Questions = append(rep.Questions, res)
		if res.Vector > 0 {
			rep.Summary.VectorHit++
			rep.Summary.VectorMRR += 1 / float64(res.Vector)
		}
		if res.Lexical > 0 {
			rep.Summary.LexicalHit++
			rep.Summary.LexicalMRR += 1 / float64(res.Lexical)
		}
		if res.Hybrid > 0 {
			rep.Summary.HybridHit++
			rep.Summary.HybridMRR += 1 / float64(res.Hybrid)
		}

		fmt.Printf("%-4s %-10s %-8s %-8s %-8s %s\n",
			q.ID, q.Kind, rankText(res.Vector), rankText(res.Lexical), rankText(res.Hybrid), strings.Join(q.Expected, ", "))
		if *details {
			printHits("vector", vectorHits)
			printHits("lexical", lexicalHits)
			printHits("hybrid", hybridHits)
		}
	}

	n := float64(len(questions))
	if n > 0 {
		rep.Summary.VectorMRR /= n
		rep.Summary.LexicalMRR /= n
		rep.Summary.HybridMRR /= n
	}
	fmt.Printf("\nвсего: vector %d/%d (MRR %.3f) · lexical %d/%d (MRR %.3f) · hybrid %d/%d (MRR %.3f)\n",
		rep.Summary.VectorHit, len(questions), rep.Summary.VectorMRR,
		rep.Summary.LexicalHit, len(questions), rep.Summary.LexicalMRR,
		rep.Summary.HybridHit, len(questions), rep.Summary.HybridMRR)

	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		log.Fatalf("rag-lex-bench: %v", err)
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		log.Fatalf("rag-lex-bench: %v", err)
	}
	fmt.Printf("отчёт: %s\n", *outPath)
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
	for i := range qs {
		if strings.TrimSpace(qs[i].ID) == "" {
			return nil, fmt.Errorf("вопрос #%d без id", i+1)
		}
		if len(qs[i].Expected) == 0 {
			return nil, fmt.Errorf("вопрос %s без expected", qs[i].ID)
		}
	}
	return qs, nil
}

func firstRank(hits []rag.Hit, expected []string) int {
	for i, hit := range hits {
		if containsAll(hit.Text, expected) {
			return i + 1
		}
	}
	return 0
}

func topLabel(hits []rag.Hit) string {
	if len(hits) == 0 {
		return ""
	}
	h := hits[0]
	label := shortID(h.ChunkID)
	if h.File != "" {
		label += " " + filepath.Base(h.File)
	}
	if h.Section != "" {
		label += " · " + h.Section
	}
	return label
}

func shortID(id string) string {
	if i := strings.LastIndex(id, ":"); i >= 0 {
		return "…" + id[i:]
	}
	return id
}

func rankText(rank int) string {
	if rank == 0 {
		return "MISS"
	}
	return fmt.Sprintf("#%d", rank)
}

func printHits(mode string, hits []rag.Hit) {
	fmt.Printf("  %s:\n", mode)
	for i, hit := range hits {
		fmt.Printf("    #%d %-10s score=%.4f %s · %s\n",
			i+1, shortID(hit.ChunkID), hit.Score, filepath.Base(hit.File), hit.Section)
	}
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

func normalize(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "ё", "е"))
	return strings.Join(strings.Fields(s), " ")
}
