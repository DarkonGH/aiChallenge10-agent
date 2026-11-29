// Command mcp-forex-summary — MCP-сервер текстовых сводок по накопленным
// замерам курса. Он читает тот же FOREX_STORE, что и mcp-forex, и не ходит
// в сеть: цифры уже собраны, остаётся агрегировать их и объяснить словами.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/DarkonGH/aiChallenge10-agent/internal/forex"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type summaryArgs struct {
	Pair string `json:"pair,omitempty" jsonschema:"валютная пара, например USD/RUB; по умолчанию USD/RUB"`
	From string `json:"from,omitempty" jsonschema:"начало периода RFC3339; пусто — без ограничения"`
	To   string `json:"to,omitempty" jsonschema:"конец периода RFC3339; пусто — до последнего замера"`
}

type summaryResult struct {
	Pair    string       `json:"pair"`
	Count   int          `json:"count"`
	From    string       `json:"from,omitempty"`
	To      string       `json:"to,omitempty"`
	Summary string       `json:"summary"`
	Report  forex.Report `json:"report"`
}

func main() {
	store, err := forex.NewStore(forex.DefaultStorePath())
	if err != nil {
		log.Fatalf("mcp-forex-summary: %v", err)
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    "goagent-forex-summary",
		Version: "1.0.0",
	}, nil)

	mcp.AddTool(server, &mcp.Tool{
		Name: "summary_forex",
		Description: "Построить сводку по уже накопленным замерам курса: count, min, max, avg, " +
			"delta и короткий текст на русском. Читает тот же журнал, что mcp-forex; " +
			"в сеть не ходит и новые замеры не создаёт. Используй для периодической " +
			"сводки во время серии замеров или для итогового отчёта по периоду.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, args summaryArgs) (*mcp.CallToolResult, summaryResult, error) {
		pair := args.Pair
		if pair == "" {
			pair = "USD/RUB"
		}
		base, quote, err := forex.ParsePair(pair)
		if err != nil {
			return nil, summaryResult{}, err
		}
		from, err := optionalTime(args.From)
		if err != nil {
			return nil, summaryResult{}, fmt.Errorf("from: %w", err)
		}
		to, err := optionalTime(args.To)
		if err != nil {
			return nil, summaryResult{}, fmt.Errorf("to: %w", err)
		}
		if !from.IsZero() && !to.IsZero() && to.Before(from) {
			return nil, summaryResult{}, fmt.Errorf("to раньше from")
		}
		ticks, err := store.ReadPeriod(from, to, quote)
		if err != nil {
			return nil, summaryResult{}, err
		}
		// ReadPeriod фильтрует только quote; для пары нужен и base, иначе
		// USD/RUB и EUR/RUB смешаются и BuildReport вернёт ошибку.
		matched := ticks[:0]
		for _, tick := range ticks {
			if strings.EqualFold(tick.Base, base) {
				matched = append(matched, tick)
			}
		}
		ticks = matched
		if len(ticks) == 0 {
			return nil, summaryResult{}, fmt.Errorf("нет замеров %s/%s за указанный период", base, quote)
		}
		rep, err := forex.BuildReport(ticks)
		if err != nil {
			return nil, summaryResult{}, err
		}
		result := summaryResult{
			Pair:    base + "/" + quote,
			Count:   rep.Count,
			From:    rep.First.FetchedAt,
			To:      rep.Last.FetchedAt,
			Summary: buildSummary(rep),
			Report:  rep,
		}
		content, err := jsonContent(result)
		if err != nil {
			return nil, summaryResult{}, err
		}
		return content, result, nil
	})

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		log.Fatalf("mcp-forex-summary: %v", err)
	}
}

func buildSummary(rep forex.Report) string {
	direction := "без заметного изменения"
	switch {
	case rep.Delta > 0:
		direction = "рост"
	case rep.Delta < 0:
		direction = "снижение"
	}
	percent := 0.0
	if rep.First.Rate != 0 {
		percent = rep.Delta / rep.First.Rate * 100
	}
	return fmt.Sprintf(
		"За %d замеров %s/%s средний курс %.4f. Диапазон %.4f–%.4f, изменение %+.4f (%+.2f%%), %s.",
		rep.Count, rep.Base, rep.Quote, rep.Avg, rep.Min, rep.Max, rep.Delta, percent, direction,
	)
}

func optionalTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, err
	}
	return t, nil
}

func jsonContent(v any) (*mcp.CallToolResult, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}, nil
}
