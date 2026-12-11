#!/usr/bin/env bash
# Day28 stage 2: same retrieval, different context strategies.
# Only local models and the Day21 structural index.
set -euo pipefail
cd "$(dirname "$0")/.."

INDEX="${RAG_INDEX:-$HOME/.local/share/goagent/rag/accumul-structural.json}"
if [ ! -f "$INDEX" ]; then
  echo "day28-context: индекс не найден: $INDEX" >&2
  exit 1
fi

export OLLAMA_BASE_URL="${OLLAMA_BASE_URL:-http://127.0.0.1:11434}"
export EMBEDDING_BASE_URL=http://127.0.0.1:11434/v1
export EMBEDDING_MODEL=bge-m3
export EMBEDDING_API_KEY=ollama

# Never inherit cloud credentials from ~/.env or the caller.
unset LLM_BASE_URL LLM_MODEL LLM_EXTRA_HEADERS LLM_SUMMARY_BASE_URL LLM_SUMMARY_MODEL LLM_SUMMARY_API_KEY LLM_INVARIANT_MODEL OPENAI_API_KEY

case "$OLLAMA_BASE_URL" in
  http://127.0.0.1:11434|http://localhost:11434) ;;
  *) echo "day28-context: OLLAMA_BASE_URL должен быть loopback, получено $OLLAMA_BASE_URL" >&2; exit 1 ;;
esac

curl -fsS --max-time 3 "$OLLAMA_BASE_URL/api/tags" >/dev/null

mkdir -p results/day28 bin
go build -o bin/day28-eval ./cmd/day28-eval

run() {
  local name="$1" mode="$2" window="$3" chunk="$4" total="$5"
  echo
  echo "=== $name · mode=$mode window=$window chunk=$chunk total=$total ==="
  "$PWD/bin/day28-eval" \
    -index "$INDEX" \
    -questions testdata/day28-questions-15.json \
    -provider ollama \
    -model qwen2.5:7b \
    -top-k 5 \
    -top-k-before 50 \
    -min-score 0.60 \
    -num-ctx 4096 \
    -num-predict 512 \
    -schema-retries 2 \
    -context-mode "$mode" \
    -context-window "$window" \
    -max-chunk-chars "$chunk" \
    -max-total-chars "$total" \
    -out "results/day28/context-$name.json" 2>&1 | tee "results/day28/context-$name.log"
}

# Baseline: five full chunks.
run full full 3 600 2500
# Week 2 window: only the first three chunks, no compression.
run window window 3 600 2500
# Week 2 summary analogue: best contiguous span per chunk.
run summary summary 3 600 2500
# Week 2 facts analogue: one query-relevant sentence per chunk, global budget.
run facts facts 3 600 1800

echo
echo "готово: results/day28/context-*.json"
