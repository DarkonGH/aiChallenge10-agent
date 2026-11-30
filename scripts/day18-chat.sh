#!/usr/bin/env bash
# День 18: пользователь просит агента запустить проверку курса по расписанию.
# Модель сама строит цепочку: run_tool_schedule повторяет mcp_forex_collect_forex,
# а раз в минуту вызывает mcp_forex_summary_summary_forex. Текстовая сводка
# теперь делает MCP-сервер, а не локальный LLM-инструмент агента.
set -euo pipefail
cd "$(dirname "$0")/.."

ROOT=${ROOT:-/tmp/day18-chat}
DATA="$ROOT/data"
STORE="$ROOT/forex.jsonl"
LOG=${LOG:-/tmp/day18-chat.log}
MODEL=${MODEL:-opencode-go/deepseek-v4.1-flash}

set -a
[ -f "$HOME/.env" ] && . "$HOME/.env"
set +a

rm -rf "$ROOT"
mkdir -p "$DATA" bin

GOTOOLCHAIN=local go build -o bin/mcp-forex ./cmd/mcp-forex
GOTOOLCHAIN=local go build -o bin/mcp-forex-summary ./cmd/mcp-forex-summary
GOTOOLCHAIN=local go build -o goagent .

FOREX_STORE="$STORE" ./goagent \
  -data "$DATA" \
  -session demo \
  -model "$MODEL" \
  -mcp-config testdata/day18-mcp.json \
  -mcp-approval=allow \
  -no-memory \
  -skip-profile \
  -no-reasoning \
  -script testdata/day18-chat.txt \
  -script-delay 2s \
  2>&1 | tee "$LOG"

python3 scripts/check_day18_chat.py "$STORE" "$LOG" "$DATA"
