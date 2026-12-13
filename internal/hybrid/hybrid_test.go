package hybrid

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type stubGen struct {
	name    string
	replies []string
	err     error
	calls   int
}

func (s *stubGen) Name() string { return s.name }

func (s *stubGen) Generate(ctx context.Context, prompt string) (Attempt, error) {
	s.calls++
	a := Attempt{Source: s.name, Model: "stub"}
	if s.err != nil {
		a.Error = s.err.Error()
		return a, s.err
	}
	i := s.calls - 1
	if i >= len(s.replies) {
		i = len(s.replies) - 1
	}
	a.Answer = s.replies[i]
	return a, nil
}

type stubJudge struct {
	result JudgeResult
	err    error
	calls  int
}

func (s *stubJudge) Review(ctx context.Context, req Request, answer string) (JudgeResult, time.Duration, error) {
	s.calls++
	return s.result, 0, s.err
}

func passJudge() *stubJudge {
	return &stubJudge{result: JudgeResult{Verdict: "pass", Score: 0.95}}
}

func failJudge() *stubJudge {
	return &stubJudge{result: JudgeResult{Verdict: "fail", Score: 0.2, Reasons: []string{"неверно"}}}
}

func TestPolicyPrivateAndPII(t *testing.T) {
	p := DefaultPolicy()
	a := p.Analyze(Request{Kind: KindPrivate, Private: true, Prompt: "обычный текст"})
	if !a.Private {
		t.Fatal("private flag ignored")
	}
	a = p.Analyze(Request{Prompt: "Паспорт 4512 345678, зарплата 100000"})
	if !a.Private || !a.PIIDetected {
		t.Fatalf("PII not detected: %+v", a)
	}
	if len(a.PIIKinds) == 0 {
		t.Fatal("PII kinds empty")
	}
	a = p.Analyze(Request{Prompt: "краткий вопрос"})
	if a.Private || a.Long {
		t.Fatalf("simple request misclassified: %+v", a)
	}
}

func TestPolicyLongAndComplex(t *testing.T) {
	p := DefaultPolicy()
	a := p.Analyze(Request{Prompt: strings.Repeat("слово ", 800)})
	if !a.Long {
		t.Fatalf("long prompt not detected: %+v", a)
	}
	a = p.Analyze(Request{Prompt: "Найди ошибку в коде и объясни, как исправить"})
	if !a.Complex {
		t.Fatalf("complex prompt not detected: %+v", a)
	}
}

func TestValidateContract(t *testing.T) {
	n := 225000.0
	if err := ValidateContract("Итого 225 000 рублей", Contract{Type: "numeric", Number: &n}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateContract("Итого 224 000 рублей", Contract{Type: "numeric", Number: &n}); err == nil {
		t.Fatal("wrong number accepted")
	}
	if err := ValidateContract("филиал A самый рентабельный", Contract{Type: "contains", Contains: []string{"A", "рентабель"}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateContract(`{"name":"Иван","amount":1250,"date":"2025"}`, Contract{Type: "json", Fields: []string{"name", "amount", "date"}}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateContract("```json\n{\"name\":\"Иван\"}\n```", Contract{Type: "json", Fields: []string{"name", "amount"}}); err == nil {
		t.Fatal("missing field accepted")
	}
}

func TestConsistencyScore(t *testing.T) {
	score, ok := ConsistencyScore("Аня 18, Боря 15, Вера 13", "Аня 18 лет, Боря 15 лет, Вера 13 лет")
	if !ok || score < 0.7 {
		t.Fatalf("consistent answers rejected: %.2f %v", score, ok)
	}
	score, ok = ConsistencyScore("Ответ 410", "Ответ 411")
	if ok && score >= 0.7 {
		t.Fatalf("different numbers accepted: %.2f %v", score, ok)
	}
}

func TestRunnerPrivateNeverCloud(t *testing.T) {
	local := &stubGen{name: "local", replies: []string{"не знаю"}}
	alt := &stubGen{name: "local_alt", replies: []string{"не знаю"}}
	cloud := &stubGen{name: "cloud", replies: []string{"410"}}
	judge := failJudge()
	r := NewRunner(local, alt, cloud, judge)
	r.JudgeThreshold = 0.75

	res := r.Run(context.Background(), Request{
		ID: "p", Kind: KindPrivate, Private: true, Prompt: "секрет: зарплата 100",
		Contract: Contract{Type: "numeric", Number: floatPtr(410)},
	})
	if cloud.calls != 0 {
		t.Fatalf("private request went to cloud: %d", cloud.calls)
	}
	if res.Route != "local_degraded" {
		t.Fatalf("route = %q, want local_degraded", res.Route)
	}
	if !strings.HasPrefix(res.Reason, "private_") {
		t.Fatalf("reason = %q", res.Reason)
	}
}

func TestRunnerOfflineNeverCloud(t *testing.T) {
	local := &stubGen{name: "local", replies: []string{"410"}}
	alt := &stubGen{name: "local_alt", replies: []string{"410"}}
	cloud := &stubGen{name: "cloud", replies: []string{"410"}}
	r := NewRunner(local, alt, cloud, passJudge())
	r.Offline = true
	r.Policy.Offline = true

	res := r.Run(context.Background(), Request{
		ID: "s", Kind: KindSimple, Prompt: "17*23+19",
		Contract: Contract{Type: "numeric", Number: floatPtr(410)},
	})
	if cloud.calls != 0 {
		t.Fatalf("offline run called cloud: %d", cloud.calls)
	}
	if res.Route != "local" {
		t.Fatalf("route = %q, want local", res.Route)
	}
}

func TestRunnerEscalatesOnContract(t *testing.T) {
	local := &stubGen{name: "local", replies: []string{"42"}}
	alt := &stubGen{name: "local_alt", replies: []string{"42"}}
	cloud := &stubGen{name: "cloud", replies: []string{"410"}}
	r := NewRunner(local, alt, cloud, passJudge())

	res := r.Run(context.Background(), Request{
		ID: "s", Kind: KindSimple, Prompt: "17*23+19",
		Contract: Contract{Type: "numeric", Number: floatPtr(410)},
	})
	if cloud.calls != 1 {
		t.Fatalf("cloud calls = %d, want 1", cloud.calls)
	}
	if res.Route != "cloud" || res.Reason != "contract" {
		t.Fatalf("route/reason = %q/%q", res.Route, res.Reason)
	}
	if !res.Correct {
		t.Fatal("cloud answer scored wrong")
	}
}

func TestRunnerEscalatesOnConsistency(t *testing.T) {
	local := &stubGen{name: "local", replies: []string{"410"}}
	alt := &stubGen{name: "local_alt", replies: []string{"411"}}
	cloud := &stubGen{name: "cloud", replies: []string{"410"}}
	r := NewRunner(local, alt, cloud, passJudge())

	res := r.Run(context.Background(), Request{
		ID: "c", Kind: KindComplex, Prompt: "посчитай 17*23+19",
		Contract: Contract{Type: "numeric", Number: floatPtr(410)},
	})
	if alt.calls != 1 {
		t.Fatalf("consistency calls = %d", alt.calls)
	}
	if cloud.calls != 1 || res.Reason != "inconsistent" {
		t.Fatalf("route=%s reason=%s cloud=%d", res.Route, res.Reason, cloud.calls)
	}
}

func TestRunnerCloudDownFallsBack(t *testing.T) {
	local := &stubGen{name: "local", replies: []string{"42"}}
	alt := &stubGen{name: "local_alt", replies: []string{"42"}}
	cloud := &stubGen{name: "cloud", err: errors.New("network unreachable")}
	r := NewRunner(local, alt, cloud, passJudge())

	res := r.Run(context.Background(), Request{
		ID: "s", Kind: KindSimple, Prompt: "17*23+19",
		Contract: Contract{Type: "numeric", Number: floatPtr(410)},
	})
	if res.Route != "local_degraded" || res.Reason != "cloud_unavailable" {
		t.Fatalf("route/reason = %q/%q", res.Route, res.Reason)
	}
	if !r.CloudDown() {
		t.Fatal("circuit breaker did not open")
	}
}

func TestResetCloud(t *testing.T) {
	r := &Runner{cloudDown: true, cloudErr: "404 model not found"}
	r.ResetCloud()
	if r.CloudDown() || r.CloudError() != "" {
		t.Fatalf("breaker not reset: down=%v err=%q", r.CloudDown(), r.CloudError())
	}
}

func TestSummaryCounts(t *testing.T) {
	results := []Result{
		{ID: "a", Route: "local", Correct: true, RequestBytes: 10, Final: "0123456789", Local: Attempt{PromptTokens: 3, CompletionTokens: 2}},
		{ID: "b", Route: "cloud", Correct: false, RequestBytes: 20, Cloud: &Attempt{PromptTokens: 5, CompletionTokens: 4, CostUSD: 0.001}, CloudBytes: 25},
		{ID: "c", Route: "local_degraded", Correct: true, RequestBytes: 30, Final: "x", Private: true},
	}
	s := Summarize("test", results)
	if s.Total != 3 || s.Local != 1 || s.Cloud != 1 || s.LocalDegraded != 1 {
		t.Fatalf("routes: %+v", s)
	}
	if s.CorrectTotal != 2 || s.CorrectLocal != 2 || s.CorrectCloud != 0 {
		t.Fatalf("correct: %+v", s)
	}
	if s.RequestBytes != 60 || s.LocalRequestBytesKept != 40 {
		t.Fatalf("bytes: %+v", s)
	}
	if s.CloudCostUSD != 0.001 || s.CloudPromptTokens != 5 {
		t.Fatalf("cloud: %+v", s)
	}
	if s.Private != 1 || s.PrivateLocal != 1 {
		t.Fatalf("private: %+v", s)
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestBenchmarkFile(t *testing.T) {
	reqs, err := LoadRequests("../../testdata/day30/requests.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 20 {
		t.Fatalf("запросов %d, нужно 20", len(reqs))
	}
	var private, long, complex int
	for _, r := range reqs {
		switch r.Kind {
		case KindPrivate:
			private++
			if kinds, ok := DetectPII(r.Prompt); !ok || len(kinds) == 0 {
				t.Fatalf("%s: PII не найдены", r.ID)
			}
		case KindLong:
			long++
			a := DefaultPolicy().Analyze(r)
			if !a.Long {
				t.Fatalf("%s: длинный запрос не распознан (%d ток.)", r.ID, a.Tokens)
			}
		case KindComplex:
			complex++
		}
	}
	if private != 4 || long != 3 || complex != 7 {
		t.Fatalf("private=%d long=%d complex=%d", private, long, complex)
	}
}
