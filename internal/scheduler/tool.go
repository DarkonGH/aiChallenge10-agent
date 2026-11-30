package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ToolCaller — минимальная часть приложения, нужная универсальному
// планировщику. Он не знает, локальный это инструмент или MCP: маршрутизацию
// и проверку допустимых имён делает вызывающая сторона.
type ToolCaller interface {
	CallTool(ctx context.Context, tool string, raw json.RawMessage) (string, error)
}

// ToolConfig описывает повторяющийся вызов одного инструмента.
type ToolConfig struct {
	Tool         string
	Args         json.RawMessage
	Interval     time.Duration
	Delay        time.Duration
	Duration     time.Duration
	ReportEvery  time.Duration
	SummaryTool  string
	SummaryArgs  json.RawMessage
	SummaryEvery time.Duration
	Log          func(string)
	OnResult     func(ToolResult)
	OnSummary    func(ToolResult)
}

// ToolResult — один успешный вызов инструмента.
type ToolResult struct {
	Run    int       `json:"run"`
	At     time.Time `json:"at"`
	Output string    `json:"output"`
}

// RunOnce выполняет инструмент один раз, при необходимости после задержки.
// Это отдельный путь для просьб «через 30 секунд» и «собери отчёт один раз»:
// у него нет interval/duration/report, поэтому модели не нужно заполнять
// расписание, которого пользователь не просил.
func RunOnce(ctx context.Context, caller ToolCaller, cfg ToolConfig) (ToolResult, error) {
	if caller == nil {
		return ToolResult{}, fmt.Errorf("планировщик: нет вызывающей стороны")
	}
	if strings.TrimSpace(cfg.Tool) == "" {
		return ToolResult{}, fmt.Errorf("планировщик: не задан инструмент")
	}
	if cfg.Delay < 0 {
		return ToolResult{}, fmt.Errorf("планировщик: задержка не может быть отрицательной")
	}
	if len(cfg.Args) == 0 || string(cfg.Args) == "null" {
		cfg.Args = json.RawMessage("{}")
	}

	logf := cfg.Log
	if logf == nil {
		logf = func(s string) { fmt.Println(s) }
	}

	logf(fmt.Sprintf("[разовый запуск] инструмент %s", cfg.Tool))
	if cfg.Delay > 0 {
		logf(fmt.Sprintf("[разовый запуск] старт через %s", cfg.Delay))
	}
	if err := wait(ctx, cfg.Delay); err != nil {
		return ToolResult{}, err
	}

	out, err := caller.CallTool(ctx, cfg.Tool, cfg.Args)
	if err != nil {
		if ctx.Err() != nil {
			return ToolResult{}, ctx.Err()
		}
		return ToolResult{}, fmt.Errorf("планировщик: %w", err)
	}
	res := ToolResult{Run: 1, At: time.Now().UTC(), Output: out}
	logf(fmt.Sprintf("[разовый запуск] %s → %s", cfg.Tool, shortLine(out, 220)))
	return res, nil
}

// RunTool выполняет инструмент по расписанию и возвращает все успешные
// результаты. Ошибки отдельных запусков не останавливают цикл — так же, как
// в forex-планировщике; если не удался ни один запуск, возвращается последняя
// причина.
func RunTool(ctx context.Context, caller ToolCaller, cfg ToolConfig) ([]ToolResult, error) {
	if caller == nil {
		return nil, fmt.Errorf("планировщик: нет вызывающей стороны")
	}
	if strings.TrimSpace(cfg.Tool) == "" {
		return nil, fmt.Errorf("планировщик: не задан инструмент")
	}
	if cfg.Interval <= 0 {
		return nil, fmt.Errorf("планировщик: интервал должен быть больше нуля")
	}
	if cfg.Delay < 0 {
		return nil, fmt.Errorf("планировщик: задержка не может быть отрицательной")
	}
	if cfg.Duration <= 0 {
		return nil, fmt.Errorf("планировщик: длительность должна быть больше нуля")
	}
	if cfg.ReportEvery <= 0 {
		return nil, fmt.Errorf("планировщик: отчётный интервал должен быть больше нуля")
	}
	if cfg.SummaryTool != "" && cfg.SummaryEvery <= 0 {
		return nil, fmt.Errorf("планировщик: интервал сводки должен быть больше нуля")
	}
	if len(cfg.Args) == 0 || string(cfg.Args) == "null" {
		cfg.Args = json.RawMessage("{}")
	}
	if len(cfg.SummaryArgs) == 0 || string(cfg.SummaryArgs) == "null" {
		cfg.SummaryArgs = json.RawMessage("{}")
	}

	logf := cfg.Log
	if logf == nil {
		logf = func(s string) { fmt.Println(s) }
	}

	logf(fmt.Sprintf("[планировщик] инструмент %s, интервал %s, длительность %s, отчёт каждые %s",
		cfg.Tool, cfg.Interval, cfg.Duration, cfg.ReportEvery))
	if cfg.SummaryTool != "" {
		logf(fmt.Sprintf("[планировщик] сводка %s каждые %s", cfg.SummaryTool, cfg.SummaryEvery))
	}
	if cfg.Delay > 0 {
		logf(fmt.Sprintf("[планировщик] старт через %s", cfg.Delay))
	}
	if err := wait(ctx, cfg.Delay); err != nil {
		return nil, err
	}

	started := time.Now().UTC()
	lastReport := started
	lastSummary := started
	lastSummaryRun := 0
	attempts, success := 0, 0
	var lastErr error
	results := make([]ToolResult, 0)
	summaries := make([]ToolResult, 0)

	// Как и в forex-планировщике, число запусков считаем от длительности, а
	// паузу — от общего старта. Иначе время, потраченное на сам инструмент,
	// сдвигает каждый следующий запуск и последний не успевает.
	limit := int(cfg.Duration / cfg.Interval)
	if limit < 1 {
		limit = 1
	}

	for {
		if attempts >= limit {
			break
		}
		if attempts > 0 {
			next := started.Add(time.Duration(attempts) * cfg.Interval)
			if err := waitUntil(ctx, next); err != nil {
				return results, err
			}
			if time.Now().After(started.Add(cfg.Duration)) {
				break
			}
		}
		attempts++

		out, err := caller.CallTool(ctx, cfg.Tool, cfg.Args)
		if err != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			lastErr = err
			logf(fmt.Sprintf("[запуск %d] ошибка: %v", attempts, err))
			continue
		}
		success++
		res := ToolResult{
			Run:    success,
			At:     time.Now().UTC(),
			Output: out,
		}
		results = append(results, res)
		if cfg.OnResult != nil {
			cfg.OnResult(res)
		}
		logf(fmt.Sprintf("[запуск %d] %s → %s", success, cfg.Tool, shortLine(out, 220)))

		if time.Since(lastReport) >= cfg.ReportEvery {
			logf(fmt.Sprintf("[отчёт после %d] %s: запусков %d, успешных %d, последний: %s",
				success, cfg.Tool, attempts, success, shortLine(out, 220)))
			lastReport = time.Now()
		}

		if cfg.SummaryTool != "" && time.Since(lastSummary) >= cfg.SummaryEvery {
			res, err := callSummary(ctx, caller, cfg, started, len(summaries)+1)
			if err != nil {
				if ctx.Err() != nil {
					return results, ctx.Err()
				}
				logf(fmt.Sprintf("[сводка после %d] ошибка: %v", success, err))
			} else {
				summaries = append(summaries, res)
				lastSummary = time.Now()
				lastSummaryRun = success
				if cfg.OnSummary != nil {
					cfg.OnSummary(res)
				}
				logf(fmt.Sprintf("[сводка %d] после %d запусков: %s → %s",
					res.Run, success, cfg.SummaryTool, shortLine(res.Output, 220)))
			}
		}
	}

	if success == 0 {
		if lastErr != nil {
			return results, fmt.Errorf("планировщик: ни одного успешного запуска; последняя ошибка: %w", lastErr)
		}
		return results, fmt.Errorf("планировщик: ни одного успешного запуска")
	}

	if cfg.SummaryTool != "" {
		if success > lastSummaryRun {
			res, err := callSummary(ctx, caller, cfg, started, len(summaries)+1)
			if err != nil {
				logf(fmt.Sprintf("[итоговая сводка] ошибка: %v", err))
			} else {
				summaries = append(summaries, res)
				if cfg.OnSummary != nil {
					cfg.OnSummary(res)
				}
				logf(fmt.Sprintf("[итоговая сводка] %s → %s", cfg.SummaryTool, shortLine(res.Output, 220)))
			}
		} else if len(summaries) > 0 {
			// Последняя периодическая сводка уже покрывает все запуски.
			// Не вызываем инструмент повторно, но помечаем её как итоговую.
			final := summaries[len(summaries)-1]
			logf(fmt.Sprintf("[итоговая сводка] %s → %s", cfg.SummaryTool, shortLine(final.Output, 220)))
		}
	}

	last := results[len(results)-1]
	logf(fmt.Sprintf("[итог] %s: успешных запусков %d из %d, последний: %s",
		cfg.Tool, success, attempts, shortLine(last.Output, 220)))
	return results, nil
}

// callSummary вызывает companion-инструмент сводки. Если модель не задала
// from, подставляем начало серии: сводка должна охватывать все замеры, а не
// случайное окно, которое выбрал инструмент по умолчанию.
func callSummary(ctx context.Context, caller ToolCaller, cfg ToolConfig, started time.Time, run int) (ToolResult, error) {
	raw := cfg.SummaryArgs
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return ToolResult{}, fmt.Errorf("аргументы сводки: %w", err)
	}
	if args == nil {
		args = map[string]any{}
	}
	if _, ok := args["from"]; !ok {
		args["from"] = started.Format(time.RFC3339Nano)
	}
	merged, err := json.Marshal(args)
	if err != nil {
		return ToolResult{}, fmt.Errorf("аргументы сводки: %w", err)
	}
	out, err := caller.CallTool(ctx, cfg.SummaryTool, merged)
	if err != nil {
		return ToolResult{}, err
	}
	return ToolResult{Run: run, At: time.Now().UTC(), Output: out}, nil
}

func shortLine(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}
