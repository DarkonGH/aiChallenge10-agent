#!/usr/bin/env bash
# День 20: оркестрация нескольких MCP-серверов.
# Сценарии: длинный флоу по notes/docs/text + calc, недоступный сервер,
# повторное чтение через универсальный планировщик.
set -euo pipefail
cd "$(dirname "$0")/.."

ROOT=${ROOT:-/tmp/day20-demo}
DATA="$ROOT/data"
WORK="$ROOT/work"
REPORTS="$WORK/reports"
NOTES_ROOT="$WORK/notes"
DOCS_ROOT="$WORK/docs"
FOREX_STORE="$ROOT/forex.jsonl"
LOG=${LOG:-/tmp/day20-demo.log}
MODEL=${MODEL:-opencode-go/deepseek-v4.1-flash}

set -a
[ -f "$HOME/.env" ] && . "$HOME/.env"
WORK="$WORK" REPORTS="$REPORTS" NOTES_ROOT="$NOTES_ROOT" DOCS_ROOT="$DOCS_ROOT"
TEXT_SEARCH_ROOT="$WORK" TEXT_OUT_DIR="$REPORTS"
set +a

rm -rf "$ROOT"
mkdir -p "$DATA" "$REPORTS" "$NOTES_ROOT" "$DOCS_ROOT" bin
cp -R testdata/day20-notes/. "$NOTES_ROOT/"
cp -R testdata/day20-docs/. "$DOCS_ROOT/"

GOTOOLCHAIN=local go build -o goagent .
GOTOOLCHAIN=local go build -o bin/mcp-forex ./cmd/mcp-forex
go build -o bin/mcp-forex-summary ./cmd/mcp-forex-summary
go build -o bin/mcp-text ./cmd/mcp-text

./goagent \
  -workdir "$WORK" \
  -data "$DATA" \
  -session demo \
  -model "$MODEL" \
  -mcp-config testdata/day20-mcp.json \
  -mcp-approval=allow \
  -invariant-check keywords \
  -no-memory \
  -skip-profile \
  -no-reasoning \
  -max-tool-chars 6000 \
  -max-prompt-tokens 16000 \
  -max-steps 40 \
  -script testdata/day20-chat.txt \
  -script-delay 2s \
  2>&1 | tee "$LOG"

python3 scripts/check_day20.py "$REPORTS" "$LOG" "$DATA" "$WORK"
