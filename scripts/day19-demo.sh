#!/usr/bin/env bash
# День 19: один MCP-сервер text и цепочка из трёх инструментов.
# Модель сама вызывает search → summarize → save_to_file, а затем проверяет
# остановку на пустом поиске и на ошибке summarize.
set -euo pipefail

ROOT=/tmp/day19-demo
DATA="$ROOT/data"
WORK="$ROOT/work"
REPORTS="$WORK/reports"
LOG=/tmp/day19-demo.log
MODEL="${MODEL:-opencode-go/deepseek-v4.1-flash}"

set -a
[ -f "$HOME/.env" ] && . "$HOME/.env"
set +a

rm -rf "$ROOT"
mkdir -p "$DATA" "$WORK/notes" "$REPORTS" bin
cp testdata/day19-notes/*.md "$WORK/notes/"

GOTOOLCHAIN=local go build -o goagent .
GOTOOLCHAIN=local go build -o bin/mcp-text ./cmd/mcp-text

TEXT_SEARCH_ROOT="$WORK" \
TEXT_OUT_DIR="$REPORTS" \
./goagent \
  -workdir "$WORK" \
  -data "$DATA" \
  -session demo \
  -model "$MODEL" \
  -mcp-config testdata/day19-mcp.json \
  -mcp-approval=allow \
  -invariant-check keywords \
  -no-memory \
  -skip-profile \
  -no-reasoning \
  -max-tool-chars 6000 \
  -max-prompt-tokens 16000 \
  -max-steps 20 \
  -script testdata/day19-chat.txt \
  -script-delay 2s 2>&1 | tee "$LOG"

python3 scripts/check_day19.py "$REPORTS" "$LOG" "$DATA" "$WORK"
