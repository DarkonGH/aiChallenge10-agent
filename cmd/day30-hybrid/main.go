// Command day30-hybrid runs the local-first router: local model, code checks,
// optional escalation to cloud. It supports a batch benchmark, a single -ask
// request, an -offline run and an -all-cloud counterfactual.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/hybrid"
	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
)

type config struct {
	Mode         string  `json:"mode"`
	LocalModel   string  `json:"local_model"`
	JudgeModel   string  `json:"judge_model"`
	CloudModel   string  `json:"cloud_model"`
	LocalCtx     int     `json:"local_ctx"`
	LocalPredict int     `json:"local_predict"`
	Consistency  float64 `json:"consistency_threshold"`
	JudgeScore   float64 `json:"judge_threshold"`
	Offline      bool    `json:"offline"`
}

type output struct {
	StartedAt  string          `json:"started_at"`
	FinishedAt string          `json:"finished_at"`
	Config     config          `json:"config"`
	Summary    hybrid.Summary  `json:"summary"`
	Results    []hybrid.Result `json:"results"`
}

func main() {
	log.SetFlags(0)
	requestsPath := flag.String("requests", "testdata/day30/requests.json", "JSON с 20 запросами")
	outPath := flag.String("out", "", "куда сохранить JSON-отчёт")
	logPath := flag.String("log", "", "дублировать консольный вывод в файл")
	ask := flag.String("ask", "", "один запрос вместо файла")
	offline := flag.Bool("offline", false, "не обращаться в облако")
	allCloud := flag.Bool("all-cloud", false, "контрфакт: все запросы в облако")
	localModel := flag.String("local-model", "qwen2.5:14b-instruct-q8_0", "локальная модель Ollama")
	judgeModel := flag.String("judge-model", "", "модель судьи; пусто — local-model")
	cloudModel := flag.String("cloud-model", "opencode-go/deepseek-v4.1-flash", "облачная модель")
	localCtx := flag.Int("local-ctx", 2048, "num_ctx локальной модели")
	localPredict := flag.Int("local-predict", 512, "num_predict локальной модели")
	judgePredict := flag.Int("judge-predict", 220, "num_predict судьи")
	cloudMax := flag.Int("cloud-max-tokens", 8192, "max_tokens облака")
	consistency := flag.Float64("consistency", 0.7, "порог self-consistency")
	judgeThreshold := flag.Float64("judge-threshold", 0.75, "минимальный score судьи")
	seed := flag.Int("seed", 42, "seed первого локального прогона")
	seed2 := flag.Int("seed2", 43, "seed второго локального прогона")
	timeout := flag.Duration("timeout", 180*time.Second, "таймаут одного запроса")
	cloudURL := flag.String("cloud-url", "", "переопределить LLM_BASE_URL")
	cloudKey := flag.String("cloud-key", "", "переопределить OPENAI_API_KEY")
	flag.Parse()

	if *allCloud && *offline {
		log.Fatal("day30-hybrid: -all-cloud и -offline несовместимы")
	}

	var w io.Writer = os.Stdout
	if *logPath != "" {
		f, err := os.Create(*logPath)
		if err != nil {
			log.Fatalf("day30-hybrid: лог: %v", err)
		}
		defer f.Close()
		w = io.MultiWriter(os.Stdout, f)
	}
	printf := func(format string, args ...any) { fmt.Fprintf(w, format, args...) }

	ctx := context.Background()
	local := llm.NewOllamaClient()
	if !local.Configured() {
		log.Fatal("day30-hybrid: Ollama недоступна")
	}
	if err := local.CheckModel(ctx, *localModel); err != nil {
		log.Fatalf("day30-hybrid: %v", err)
	}
	jm := *judgeModel
	if jm == "" {
		jm = *localModel
	}

	var cloud *llm.ChatClient
	if !*offline {
		if *cloudURL != "" || *cloudKey != "" {
			base, key := *cloudURL, *cloudKey
			if base == "" {
				base = os.Getenv("LLM_BASE_URL")
			}
			if key == "" {
				key = os.Getenv("OPENAI_API_KEY")
			}
			cloud = llm.NewChatClientAt(base, key)
		} else {
			cloud = llm.NewChatClient()
		}
		if !cloud.Configured() && !*offline {
			log.Fatal("day30-hybrid: облако не настроено (LLM_BASE_URL/OPENAI_API_KEY)")
		}
		cloud.SetMaxTokens(*cloudMax)
	}

	cfg := config{
		Mode:         modeName(*offline, *allCloud),
		LocalModel:   *localModel,
		JudgeModel:   jm,
		CloudModel:   *cloudModel,
		LocalCtx:     *localCtx,
		LocalPredict: *localPredict,
		Consistency:  *consistency,
		JudgeScore:   *judgeThreshold,
		Offline:      *offline,
	}
	started := time.Now()
	printf("=== Day30 · гибрид локально + облако ===\n")
	printf("режим:     %s\n", cfg.Mode)
	printf("локальная: %s · ctx=%d · predict=%d\n", *localModel, *localCtx, *localPredict)
	printf("судья:     %s · порог=%.2f · self-consistency=%.2f\n", jm, *judgeThreshold, *consistency)
	if cloud != nil {
		printf("облако:    %s\n", *cloudModel)
	} else {
		printf("облако:    отключено\n")
	}
	printf("\n")

	var reqs []hybrid.Request
	if *ask != "" {
		reqs = []hybrid.Request{{
			ID:       "ask",
			Kind:     hybrid.KindSimple,
			Prompt:   *ask,
			Question: *ask,
			Rubric:   "Ответ должен быть точным и по существу.",
			Contract: hybrid.Contract{Type: "text", MinWords: 1},
		}}
	} else {
		var err error
		reqs, err = hybrid.LoadRequests(*requestsPath)
		if err != nil {
			log.Fatalf("day30-hybrid: %v", err)
		}
		printf("запросов:  %d (%s)\n\n", len(reqs), *requestsPath)
	}

	var results []hybrid.Result
	if *allCloud {
		results = runAllCloud(ctx, reqs, cloud, *cloudModel, *timeout, printf)
	} else {
		localGen := &hybrid.OllamaGenerator{
			Client: local, Model: *localModel, NumCtx: *localCtx,
			NumPredict: *localPredict, Temperature: 0, Seed: *seed, Label: "local",
		}
		altGen := &hybrid.OllamaGenerator{
			Client: local, Model: *localModel, NumCtx: *localCtx,
			NumPredict: *localPredict, Temperature: 0.2, Seed: *seed2, Label: "local_alt",
		}
		judge := &hybrid.OllamaJudge{
			Client: local, Model: jm, NumCtx: *localCtx, NumPredict: *judgePredict,
			Timeout: 90 * time.Second,
		}
		var cloudGen hybrid.Generator
		if cloud != nil {
			cloudGen = &hybrid.CloudGenerator{Client: cloud, Model: *cloudModel, MaxTokens: *cloudMax, Temperature: 0}
		}
		runner := hybrid.NewRunner(localGen, altGen, cloudGen, judge)
		runner.Policy = hybrid.Policy{LocalCtx: *localCtx, Reserve: 400, ConsistencyThreshold: *consistency, Offline: *offline}
		runner.JudgeThreshold = *judgeThreshold
		runner.Offline = *offline

		for i, req := range reqs {
			rctx, cancel := context.WithTimeout(ctx, *timeout)
			res := runner.Run(rctx, req)
			cancel()
			results = append(results, res)
			printResult(printf, i+1, len(reqs), res)
		}
		if runner.CloudDown() {
			printf("\n! облако недоступно: %s\n", oneLine(runner.CloudError()))
			printf("! последующие запросы обслуживались только локально\n")
		}
	}

	finished := time.Now()
	summary := hybrid.Summarize(modeName(*offline, *allCloud), results)
	summary.DurationMS = finished.Sub(started).Milliseconds()
	printSummary(printf, summary)

	if *outPath != "" {
		out := output{
			StartedAt:  started.Format(time.RFC3339),
			FinishedAt: finished.Format(time.RFC3339),
			Config:     cfg,
			Summary:    summary,
			Results:    results,
		}
		data, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			log.Fatalf("day30-hybrid: JSON: %v", err)
		}
		if err := os.MkdirAll(dirOf(*outPath), 0o755); err != nil {
			log.Fatalf("day30-hybrid: каталог: %v", err)
		}
		if err := os.WriteFile(*outPath, append(data, '\n'), 0o644); err != nil {
			log.Fatalf("day30-hybrid: запись: %v", err)
		}
		printf("\nJSON: %s\n", *outPath)
	}
}

func runAllCloud(ctx context.Context, reqs []hybrid.Request, cloud *llm.ChatClient, model string, timeout time.Duration, printf func(string, ...any)) []hybrid.Result {
	gen := &hybrid.CloudGenerator{Client: cloud, Model: model, MaxTokens: 8192, Temperature: 0}
	results := make([]hybrid.Result, 0, len(reqs))
	for i, req := range reqs {
		rctx, cancel := context.WithTimeout(ctx, timeout)
		start := time.Now()
		attempt, err := gen.Generate(rctx, req.Prompt)
		cancel()
		res := hybrid.Result{
			ID: req.ID, Kind: req.Kind, Private: req.Private, Prompt: req.Prompt,
			Analysis: hybrid.DefaultPolicy().Analyze(req),
			Local:    hybrid.Attempt{Source: "none", ElapsedMS: time.Since(start).Milliseconds()},
			Cloud:    &attempt, Route: "cloud", Reason: "all_cloud",
			CostUSD: attempt.CostUSD, RequestBytes: len(req.Prompt),
			CloudBytes: len("Ты — полезный ассистент. Отвечай на русском языке, точно и по делу. Не выдумывай факты.") + len(req.Prompt),
		}
		if err != nil {
			res.Route = "error"
			res.Error = err.Error()
		} else {
			res.Final = attempt.Answer
			res.Correct = hybrid.ScoreAnswer(req, res.Final)
			if kinds, pii := hybrid.DetectPII(req.Prompt); pii {
				res.CloudPII = kinds
			}
		}
		results = append(results, res)
		printf("[%2d/%2d] %-4s %-8s cloud %5.1fs  %s\n", i+1, len(reqs), req.ID, req.Kind, float64(attempt.ElapsedMS)/1000, correctness(res))
	}
	return results
}

func printResult(printf func(string, ...any), n, total int, r hybrid.Result) {
	fmtCheck := func(v bool) string {
		if v {
			return "ok"
		}
		return "fail"
	}
	cons := "—"
	if r.Checks.Consistency != nil {
		cons = fmt.Sprintf("%s %.2f", fmtCheck(*r.Checks.Consistency), r.Checks.ConsistencyScore)
	}
	judge := "—"
	if r.Checks.JudgeScore > 0 {
		judge = fmt.Sprintf("%s %.2f", fmtCheck(r.Checks.Judge), r.Checks.JudgeScore)
	} else if !r.Checks.Judge {
		judge = "fail"
	}
	route := r.Route
	if r.Route == "local_degraded" {
		route = "local!"
	}
	printf("[%2d/%2d] %-4s %-8s local %5.1fs  fmt=%s con=%s judge=%s → %-5s %5.1fs  %s\n",
		n, total, r.ID, r.Kind, float64(r.Local.ElapsedMS)/1000,
		fmtCheck(r.Checks.Format), cons, judge, route, float64(cloudMS(r))/1000, correctness(r))
	if r.Route != "local" && r.Reason != "" {
		printf("        причина: %s\n", r.Reason)
	}
	if len(r.Checks.Reasons) > 0 && r.Route != "cloud" {
		printf("        проверки: %s\n", oneLine(strings.Join(r.Checks.Reasons, "; ")))
	}
}

func printSummary(printf func(string, ...any), s hybrid.Summary) {
	pct := func(n int) float64 {
		if s.Total == 0 {
			return 0
		}
		return float64(n) * 100 / float64(s.Total)
	}
	printf("\n=== ИТОГО (%s) ===\n", s.Mode)
	printf("обработано:      %d\n", s.Total)
	printf("локально:        %d (%.0f%%) — чисто %d, degraded %d\n", s.Local+s.LocalDegraded, pct(s.Local+s.LocalDegraded), s.Local, s.LocalDegraded)
	printf("облако:          %d (%.0f%%)\n", s.Cloud, pct(s.Cloud))
	printf("качество:        локально %d, облако %d, всего %d/%d\n", s.CorrectLocal, s.CorrectCloud, s.CorrectTotal, s.Total)
	if s.Private > 0 {
		printf("приватные:       %d, остались локально %d\n", s.Private, s.PrivateLocal)
	}
	if len(s.Escalations) > 0 {
		printf("причины облака:  %s\n", joinCounts(s.Escalations))
	}
	if len(s.Fallbacks) > 0 {
		printf("fallback:        %s\n", joinCounts(s.Fallbacks))
	}
	if s.CloudCalls > 0 {
		printf("стоимость:       $%.6f (%.4f $/1000 запросов), токены %d+%d\n",
			s.CloudCostUSD, s.CloudCostUSD/float64(s.Total)*1000, s.CloudPromptTokens, s.CloudCompletion)
	} else {
		printf("стоимость:       $0 (облако не вызывалось)\n")
	}
	kept := float64(0)
	if s.RequestBytes > 0 {
		kept = float64(s.LocalRequestBytesKept) * 100 / float64(s.RequestBytes)
	}
	printf("данные:          %.1f КБ из %.1f КБ промптов (%.0f%%) не покинули устройство; в облако %.1f КБ\n",
		float64(s.LocalRequestBytesKept)/1024, float64(s.RequestBytes)/1024, kept, float64(s.CloudBytesSent)/1024)
	if s.PIIInCloud > 0 {
		printf("PII в облаке:    %d запросов (!)\n", s.PIIInCloud)
	} else {
		printf("PII в облаке:    0\n")
	}
	printf("время:           локально %.1f с, судья %.1f с, облако %.1f с, всего %.1f с\n",
		float64(s.LocalTimeMS)/1000, float64(s.JudgeTimeMS)/1000, float64(s.CloudTimeMS)/1000, float64(s.DurationMS)/1000)
}

func correctness(r hybrid.Result) string {
	if r.Correct {
		return "верно"
	}
	return "неверно"
}

func cloudMS(r hybrid.Result) int64 {
	if r.Cloud != nil {
		return r.Cloud.ElapsedMS
	}
	return 0
}

func modeName(offline, allCloud bool) string {
	if allCloud {
		return "all-cloud"
	}
	if offline {
		return "offline"
	}
	return "online"
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len([]rune(s)) > 300 {
		r := []rune(s)
		return string(r[:300]) + "…"
	}
	return s
}

func joinCounts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func dirOf(path string) string {
	i := strings.LastIndex(path, "/")
	if i < 0 {
		return "."
	}
	return path[:i]
}
