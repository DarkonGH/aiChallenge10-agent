// Command day30-hybrid runs the local-first router: local model, code checks,
// optional escalation to cloud. It supports a batch benchmark, a single -ask
// request, an interactive REPL, an -offline run and an -all-cloud counterfactual.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/hybrid"
	"github.com/DarkonGH/aiChallenge10-agent/internal/llm"
	"github.com/DarkonGH/aiChallenge10-agent/internal/readline"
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
	interactive := flag.Bool("interactive", false, "интерактивный чат: ввод из stdin, /help, /offline, /online, /stats, /exit")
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
	cloudURL := flag.String("cloud-url", envOr("DAY30_PROXY_URL", "http://127.0.0.1:8090/v1"), "адрес прокси к облаку; ключ облака здесь не нужен")
	cloudKey := flag.String("cloud-key", envOr("DAY30_PROXY_TOKEN", "local-proxy"), "локальный токен прокси, не ключ облака")
	flag.Parse()

	if *allCloud && *offline {
		log.Fatal("day30-hybrid: -all-cloud и -offline несовместимы")
	}
	if *interactive && *allCloud {
		log.Fatal("day30-hybrid: -interactive и -all-cloud несовместимы")
	}
	if *interactive && *ask != "" {
		log.Fatal("day30-hybrid: -interactive и -ask несовместимы")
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

	// The client talks only to the Day30 proxy. The cloud API key belongs to
	// cmd/day30-proxy and is never read from this process's environment.
	// Interactive mode prepares the proxy client even with -offline so
	// /online can switch back without a restart.
	var cloud *llm.ChatClient
	if !*offline || *interactive {
		base, key := strings.TrimSpace(*cloudURL), strings.TrimSpace(*cloudKey)
		if base != "" && key != "" {
			cloud = llm.NewProxyClient(base, key)
			cloud.SetMaxTokens(*cloudMax)
		}
		if cloud == nil && !*offline {
			log.Fatal("day30-hybrid: не задан прокси (DAY30_PROXY_URL/DAY30_PROXY_TOKEN)")
		}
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
	if *interactive {
		cfg.Mode = "interactive"
	}
	started := time.Now()
	modeLabel := cfg.Mode
	if *interactive {
		if *offline {
			modeLabel = "interactive · offline"
		} else {
			modeLabel = "interactive · online"
		}
	}
	printf("=== Day30 · гибрид локально + облако ===\n")
	printf("режим:     %s\n", modeLabel)
	printf("локальная: %s · ctx=%d · predict=%d\n", *localModel, *localCtx, *localPredict)
	printf("судья:     %s · порог=%.2f · self-consistency=%.2f\n", jm, *judgeThreshold, *consistency)
	if cloud != nil {
		if *offline && *interactive {
			printf("облако:    %s · прокси %s (настроено, выключено; /online включит)\n", *cloudModel, *cloudURL)
		} else {
			printf("облако:    %s · прокси %s\n", *cloudModel, *cloudURL)
		}
	} else {
		printf("облако:    отключено\n")
	}
	printf("\n")

	if *interactive {
		if cloud == nil && !*offline {
			log.Fatal("day30-hybrid: для интерактивного режима нужно облако или -offline")
		}
		runner := newHybridRunner(local, *localModel, jm, *cloudModel, *localCtx, *localPredict, *judgePredict, *cloudMax, *seed, *seed2, *consistency, *judgeThreshold, *offline, cloud)
		printf("интерактивный режим: спросите что-нибудь или введите /help\n")
		if *offline && cloud != nil {
			printf("старт в offline; облако настроено и включится командой /online\n")
		}
		printf("\n")
		cloudBase := strings.TrimSpace(*cloudURL)
		results := runInteractive(ctx, runner, *timeout, cloud != nil, cloudBase, printf)
		if *outPath != "" {
			summary := hybrid.Summarize("interactive", results)
			summary.DurationMS = time.Since(started).Milliseconds()
			writeOutput(*outPath, cfg, started, time.Now(), summary, results, printf)
		}
		return
	}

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
		runner := newHybridRunner(local, *localModel, jm, *cloudModel, *localCtx, *localPredict, *judgePredict, *cloudMax, *seed, *seed2, *consistency, *judgeThreshold, *offline, cloud)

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
		writeOutput(*outPath, cfg, started, finished, summary, results, printf)
	}
}

func writeOutput(path string, cfg config, started, finished time.Time, summary hybrid.Summary, results []hybrid.Result, printf func(string, ...any)) {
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
	if err := os.MkdirAll(dirOf(path), 0o755); err != nil {
		log.Fatalf("day30-hybrid: каталог: %v", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		log.Fatalf("day30-hybrid: запись: %v", err)
	}
	printf("\nJSON: %s\n", path)
}

func newHybridRunner(local *llm.OllamaClient, localModel, judgeModel, cloudModel string, localCtx, localPredict, judgePredict, cloudMax, seed, seed2 int, consistency, judgeThreshold float64, offline bool, cloud *llm.ChatClient) *hybrid.Runner {
	localGen := &hybrid.OllamaGenerator{
		Client: local, Model: localModel, NumCtx: localCtx,
		NumPredict: localPredict, Temperature: 0, Seed: seed, Label: "local",
	}
	altGen := &hybrid.OllamaGenerator{
		Client: local, Model: localModel, NumCtx: localCtx,
		NumPredict: localPredict, Temperature: 0.2, Seed: seed2, Label: "local_alt",
	}
	judge := &hybrid.OllamaJudge{
		Client: local, Model: judgeModel, NumCtx: localCtx, NumPredict: judgePredict,
		Timeout: 90 * time.Second,
	}
	var cloudGen hybrid.Generator
	if cloud != nil {
		cloudGen = &hybrid.CloudGenerator{Client: cloud, Model: cloudModel, MaxTokens: cloudMax, Temperature: 0}
	}
	runner := hybrid.NewRunner(localGen, altGen, cloudGen, judge)
	runner.Policy = hybrid.Policy{LocalCtx: localCtx, Reserve: 400, ConsistencyThreshold: consistency, Offline: offline}
	runner.JudgeThreshold = judgeThreshold
	runner.Offline = offline
	return runner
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

func printInteractiveResult(printf func(string, ...any), r hybrid.Result) {
	route := r.Route
	if route == "local_degraded" {
		route = "local (degraded)"
	}
	printf("\n")
	if r.Private {
		printf("приватный запрос: облако запрещено")
		if len(r.Analysis.PIIKinds) > 0 {
			printf(" (%s)", strings.Join(r.Analysis.PIIKinds, ", "))
		}
		printf("\n")
	}
	if r.Analysis.Long {
		printf("длинный контекст: ~%d токенов, не помещается в локальное окно\n", r.Analysis.Tokens)
	} else if r.Analysis.Complex && !r.Private {
		printf("сложный запрос: два локальных прогона + consistency\n")
	}
	printf("маршрут: %s", route)
	if r.Reason != "" && r.Reason != "ok" {
		printf(" · причина: %s", r.Reason)
	}
	printf("\n")
	printf("локально: %.1f с", float64(r.Local.ElapsedMS)/1000)
	if r.Repair != nil {
		printf(" · repair %.1f с", float64(r.Repair.ElapsedMS)/1000)
	}
	if r.Second != nil {
		printf(" · второй прогон %.1f с", float64(r.Second.ElapsedMS)/1000)
	}
	if r.Cloud != nil {
		printf(" · облако %.1f с, $%.6f", float64(r.Cloud.ElapsedMS)/1000, r.CostUSD)
	}
	printf("\n")

	cons := "—"
	if r.Checks.Consistency != nil {
		cons = fmt.Sprintf("%s %.2f", boolLabel(*r.Checks.Consistency), r.Checks.ConsistencyScore)
	}
	judge := "—"
	if r.Checks.JudgeRan {
		judge = fmt.Sprintf("%s %.2f", boolLabel(r.Checks.Judge), r.Checks.JudgeScore)
	}
	printf("проверки: формат=%s контракт=%s consistency=%s судья=%s\n",
		boolLabel(r.Checks.Format), boolLabel(r.Checks.Contract), cons, judge)
	if len(r.Checks.Reasons) > 0 {
		printf("причины проверок: %s\n", oneLine(strings.Join(r.Checks.Reasons, "; ")))
	}
	if r.Cloud != nil && r.Cloud.Error != "" {
		printf("ошибка облака: %s\n", oneLine(r.Cloud.Error))
	}
	if r.Error != "" {
		printf("ошибка: %s\n", oneLine(r.Error))
	}

	if r.Route == "cloud" && strings.TrimSpace(r.Local.Answer) != "" {
		printf("\nлокальный ответ (не прошёл проверку):\n%s\n", strings.TrimSpace(r.Local.Answer))
	}

	answer := strings.TrimSpace(r.Final)
	if answer == "" {
		answer = "(пустой ответ)"
	}
	printf("\nитог:\n%s\n", answer)
}

func printInteractiveSummary(printf func(string, ...any), results []hybrid.Result, elapsed time.Duration) {
	if len(results) == 0 {
		printf("\nзапросов не было.\n")
		return
	}
	s := hybrid.Summarize("interactive", results)
	printf("\n=== ИТОГО ЗА СЕССИЮ ===\n")
	printf("запросов:  %d\n", s.Total)
	printf("локально:  %d (degraded %d), облако: %d\n", s.Local+s.LocalDegraded, s.LocalDegraded, s.Cloud)
	if len(s.Escalations) > 0 {
		printf("причины:   %s\n", joinCounts(s.Escalations))
	}
	if s.CloudCalls > 0 {
		printf("стоимость: $%.6f, токены %d+%d\n", s.CloudCostUSD, s.CloudPromptTokens, s.CloudCompletion)
	} else {
		printf("стоимость: $0 (облако не вызывалось)\n")
	}
	kept := float64(0)
	if s.RequestBytes > 0 {
		kept = float64(s.LocalRequestBytesKept) * 100 / float64(s.RequestBytes)
	}
	printf("данные:    %.1f КБ из %.1f КБ промптов (%.0f%%) остались локально; в облако %.1f КБ\n",
		float64(s.LocalRequestBytesKept)/1024, float64(s.RequestBytes)/1024, kept, float64(s.CloudBytesSent)/1024)
	printf("время:     %.1f с\n", elapsed.Seconds())
}

func runInteractive(ctx context.Context, runner *hybrid.Runner, timeout time.Duration, cloudAvailable bool, cloudBase string, printf func(string, ...any)) []hybrid.Result {
	start := time.Now()
	histPath := filepath.Join(os.TempDir(), "day30-hybrid-history")
	tty := stdinIsTerminal()
	editor := readline.NewLineEditor(tty, histPath)
	prompt := func() string {
		if runner.Offline {
			return "day30[offline]> "
		}
		if runner.CloudDown() {
			return "day30[online, cloud down]> "
		}
		return "day30[online]> "
	}

	results := make([]hybrid.Result, 0)
	for {
		p := prompt()
		if !tty {
			printf("%s", p)
		}
		line, err := editor.Read(p)
		if err != nil {
			if err != io.EOF {
				printf("\nввод: %v\n", err)
			} else {
				printf("\n")
			}
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		cmd := strings.ToLower(line)
		switch cmd {
		case "/exit", "/quit", "/q":
			printInteractiveSummary(printf, results, time.Since(start))
			return results
		case "/help", "/?":
			printf(`команды:
  /offline  — только локальная модель, облако запрещено
  /online   — вернуть облачную эскалацию (если облако настроено)
  /stats    — сводка за текущую сессию
  /exit     — выйти (/quit, /q)

подсказка: day30[offline]> — облако выключено; day30[online]> — эскалация
разрешена; day30[online, cloud down]> — облако разрешено, но breaker открыт
после сетевой ошибки. Следующая реплика проверит сеть и сбросит breaker
автоматически; /online сбрасывает его вручную.
`)
			continue
		case "/offline":
			runner.Offline = true
			runner.Policy.Offline = true
			printf("режим: offline · только локальная модель, облако запрещено\n")
			continue
		case "/online":
			if !cloudAvailable {
				printf("облако не настроено; запустите scripts/day30-proxy.sh и перезапустите\n")
				continue
			}
			runner.Offline = false
			runner.Policy.Offline = false
			runner.ResetCloud()
			printf("режим: online · облачная эскалация разрешена; breaker сброшен\n")
			continue
		case "/stats":
			printInteractiveSummary(printf, results, time.Since(start))
			continue
		}
		if strings.HasPrefix(cmd, "/") {
			printf("неизвестная команда %s; введите /help\n", line)
			continue
		}

		// A network failure opens the breaker. Do not make the user restart or
		// guess: after the link is back, probe the cloud endpoint before the
		// next request and close the breaker automatically. Auth/model errors
		// do not reset this way; they need an explicit /online after a fix.
		if !runner.Offline && cloudAvailable && runner.CloudDown() &&
			isNetworkCloudError(runner.CloudError()) && cloudReachable(ctx, cloudBase) {
			runner.ResetCloud()
			printf("сеть до облака восстановлена · breaker сброшен\n")
		}

		req := hybrid.Request{
			ID:       fmt.Sprintf("chat-%02d", len(results)+1),
			Kind:     hybrid.KindSimple,
			Prompt:   line,
			Question: line,
			Rubric:   "Ответ должен быть точным, по существу и без выдумок.",
			Contract: hybrid.Contract{Type: "text", MinWords: 1},
		}
		rctx, cancel := context.WithTimeout(ctx, timeout)
		res := runner.Run(rctx, req)
		cancel()
		results = append(results, res)
		printInteractiveResult(printf, res)
	}
	printInteractiveSummary(printf, results, time.Since(start))
	return results
}

func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// isNetworkCloudError tells transport failures apart from provider answers
// such as 401/404. Only the former should self-heal when connectivity returns.
func isNetworkCloudError(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{
		"no such host",
		"connection refused",
		"network is unreachable",
		"i/o timeout",
		"dial tcp",
		"connection reset",
		"server misbehaving",
		"temporary failure in name resolution",
		"upstream unavailable",
	} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// cloudReachable proves that the cloud path is back before the runner spends
// time on three HTTP attempts that would fail in the same way. With the
// Day30 proxy the client probes the proxy's upstream health endpoint, because
// dialing the local proxy itself says nothing about the internet.
func cloudReachable(ctx context.Context, base string) bool {
	if health, ok := proxyHealthURL(base); ok {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, health, nil)
		if err != nil {
			return false
		}
		client := &http.Client{Timeout: 2500 * time.Millisecond}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}
	addr, ok := cloudEndpointAddr(base)
	if !ok {
		return false
	}
	d := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// proxyHealthURL is set only for a local proxy. A direct cloud URL must not
// receive /healthz/upstream, and a remote proxy falls back to a TCP dial.
func proxyHealthURL(base string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1":
	default:
		return "", false
	}
	u.Path = "/healthz/upstream"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), true
}

func cloudEndpointAddr(base string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" {
		return "", false
	}
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		default:
			return "", false
		}
	}
	return net.JoinHostPort(u.Hostname(), port), true
}

func boolLabel(v bool) string {
	if v {
		return "ok"
	}
	return "fail"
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

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
