package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeToolCaller struct {
	mu       sync.Mutex
	calls    []string
	times    []time.Time
	err      error
	failTool string
}

func (f *fakeToolCaller) CallTool(_ context.Context, tool string, raw json.RawMessage) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, tool+" "+string(raw))
	f.times = append(f.times, time.Now())
	if f.failTool != "" && tool == f.failTool {
		return "", errors.New("summary boom")
	}
	if f.err != nil {
		return "", f.err
	}
	return `{"value":42}`, nil
}

func TestRunToolCollectsResultsAndReports(t *testing.T) {
	caller := &fakeToolCaller{}
	var logs []string
	results, err := RunTool(context.Background(), caller, ToolConfig{
		Tool:        "calc",
		Args:        json.RawMessage(`{"expr":"6*7"}`),
		Interval:    5 * time.Millisecond,
		Duration:    30 * time.Millisecond,
		ReportEvery: 10 * time.Millisecond,
		Log:         func(s string) { logs = append(logs, s) },
	})
	if err != nil {
		t.Fatalf("RunTool: %v", err)
	}
	if len(results) != 6 {
		t.Fatalf("ожидалось 6 запусков (30ms / 5ms), получено %d", len(results))
	}
	if results[0].Run != 1 || results[0].Output == "" {
		t.Fatalf("некорректный первый результат: %+v", results[0])
	}
	if len(caller.calls) != len(results) {
		t.Fatalf("вызовов %d, результатов %d", len(caller.calls), len(results))
	}
	if !strings.Contains(caller.calls[0], `{"expr":"6*7"}`) {
		t.Fatalf("аргументы не переданы: %q", caller.calls[0])
	}
	joined := strings.Join(logs, "\n")
	for _, want := range []string{"[планировщик]", "[запуск 1]", "[отчёт после", "[итог]"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("в логе нет %q:\n%s", want, joined)
		}
	}
}

func TestRunToolReturnsLastError(t *testing.T) {
	caller := &fakeToolCaller{err: errors.New("boom")}
	_, err := RunTool(context.Background(), caller, ToolConfig{
		Tool:        "calc",
		Args:        json.RawMessage(`{"expr":"1+1"}`),
		Interval:    5 * time.Millisecond,
		Duration:    20 * time.Millisecond,
		ReportEvery: 10 * time.Millisecond,
		Log:         func(string) {},
	})
	if err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if !strings.Contains(err.Error(), "последняя ошибка: boom") {
		t.Fatalf("нет последней ошибки: %v", err)
	}
}

func TestRunToolRejectsEmptyTool(t *testing.T) {
	_, err := RunTool(context.Background(), &fakeToolCaller{}, ToolConfig{
		Interval:    time.Millisecond,
		Duration:    time.Millisecond,
		ReportEvery: time.Millisecond,
	})
	if err == nil || !strings.Contains(err.Error(), "не задан инструмент") {
		t.Fatalf("ожидалась ошибка про инструмент, получено %v", err)
	}
}

func TestRunOnceDelaysAndCallsOnce(t *testing.T) {
	caller := &fakeToolCaller{}
	var logs []string
	start := time.Now()
	res, err := RunOnce(context.Background(), caller, ToolConfig{
		Tool:  "calc",
		Args:  json.RawMessage(`{"expr":"1+1"}`),
		Delay: 40 * time.Millisecond,
		Log:   func(s string) { logs = append(logs, s) },
	})
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 35*time.Millisecond {
		t.Fatalf("вызов не ждал задержку: %s", elapsed)
	}
	if len(caller.calls) != 1 {
		t.Fatalf("ожидался один вызов, получено %d", len(caller.calls))
	}
	if res.Run != 1 || res.Output != `{"value":42}` {
		t.Fatalf("некорректный результат: %+v", res)
	}
	joined := strings.Join(logs, "\n")
	for _, want := range []string{"[разовый запуск] инструмент calc", "старт через 40ms"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("в логе нет %q:\n%s", want, joined)
		}
	}
}

func TestRunOnceRejectsEmptyTool(t *testing.T) {
	_, err := RunOnce(context.Background(), &fakeToolCaller{}, ToolConfig{})
	if err == nil || !strings.Contains(err.Error(), "не задан инструмент") {
		t.Fatalf("ожидалась ошибка про инструмент, получено %v", err)
	}
}

func TestRunToolDelaysFirstCall(t *testing.T) {
	caller := &fakeToolCaller{}
	start := time.Now()
	results, err := RunTool(context.Background(), caller, ToolConfig{
		Tool:        "calc",
		Args:        json.RawMessage(`{"expr":"1+1"}`),
		Interval:    10 * time.Millisecond,
		Delay:       40 * time.Millisecond,
		Duration:    10 * time.Millisecond,
		ReportEvery: 10 * time.Millisecond,
		Log:         func(string) {},
	})
	if err != nil {
		t.Fatalf("RunTool: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("ожидался 1 запуск, получено %d", len(results))
	}
	if elapsed := time.Since(start); elapsed < 35*time.Millisecond {
		t.Fatalf("первый запуск не ждал задержку: %s", elapsed)
	}
}

func TestRunToolCallsSummaryCompanion(t *testing.T) {
	caller := &fakeToolCaller{}
	var logs []string
	var summaries []ToolResult
	results, err := RunTool(context.Background(), caller, ToolConfig{
		Tool:         "collect_forex",
		Args:         json.RawMessage(`{"pair":"USD/RUB"}`),
		Interval:     10 * time.Millisecond,
		Duration:     35 * time.Millisecond,
		ReportEvery:  10 * time.Millisecond,
		SummaryTool:  "summary_forex",
		SummaryEvery: 10 * time.Millisecond,
		Log:          func(s string) { logs = append(logs, s) },
		OnSummary:    func(r ToolResult) { summaries = append(summaries, r) },
	})
	if err != nil {
		t.Fatalf("RunTool: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("ожидалось 3 запуска, получено %d", len(results))
	}
	if len(summaries) == 0 {
		t.Fatal("companion-сводка не вызывалась")
	}
	var summaryCalls int
	for _, call := range caller.calls {
		if strings.HasPrefix(call, "summary_forex ") {
			summaryCalls++
			if !strings.Contains(call, `"from"`) {
				t.Fatalf("в аргументах сводки нет from: %q", call)
			}
		}
	}
	if summaryCalls == 0 {
		t.Fatal("summary_forex не вызывался")
	}
	joined := strings.Join(logs, "\n")
	for _, want := range []string{"[планировщик] сводка summary_forex", "[сводка 1]", "[итоговая сводка]"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("в логе нет %q:\n%s", want, joined)
		}
	}
}

func TestRunToolSummaryErrorDoesNotStopSeries(t *testing.T) {
	caller := &fakeToolCaller{failTool: "summary_forex"}
	var logs []string
	results, err := RunTool(context.Background(), caller, ToolConfig{
		Tool:         "collect_forex",
		Interval:     10 * time.Millisecond,
		Duration:     35 * time.Millisecond,
		ReportEvery:  10 * time.Millisecond,
		SummaryTool:  "summary_forex",
		SummaryEvery: 10 * time.Millisecond,
		Log:          func(s string) { logs = append(logs, s) },
		OnSummary: func(ToolResult) {
			t.Fatal("ошибочная сводка не должна попадать в результаты")
		},
	})
	if err != nil {
		t.Fatalf("RunTool: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("ошибка сводки остановила серию: %d запусков", len(results))
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "сводка не удалась") && !strings.Contains(joined, "summary boom") {
		t.Fatalf("ошибка сводки не залогирована:\n%s", joined)
	}
}
