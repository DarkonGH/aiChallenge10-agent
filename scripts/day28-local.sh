#!/usr/bin/env bash
# Day28 stage 1: only local models, only the Day21 structural index.
set -euo pipefail
cd "$(dirname "$0")/.."

INDEX="${RAG_INDEX:-$HOME/.local/share/goagent/rag/accumul-structural.json}"
if [ ! -f "$INDEX" ]; then
  echo "day28-local: индекс не найден: $INDEX" >&2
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
  *) echo "day28-local: OLLAMA_BASE_URL должен быть loopback, получено $OLLAMA_BASE_URL" >&2; exit 1 ;;
esac

curl -fsS --max-time 3 "$OLLAMA_BASE_URL/api/tags" >/dev/null

mkdir -p results/day28 bin
go build -o bin/day28-eval ./cmd/day28-eval

run() {
  local model="$1" topk="$2" out="$3"
  echo
  echo "=== $model · top-$topk · num_ctx=4096 ==="
  "$PWD/bin/day28-eval" \
    -index "$INDEX" \
    -questions testdata/day28-questions-15.json \
    -provider ollama \
    -model "$model" \
    -top-k "$topk" \
    -top-k-before 50 \
    -min-score 0.60 \
    -num-ctx 4096 \
    -num-predict 512 \
    -schema-retries 2 \
    -out "results/day28/$out.json" 2>&1 | tee "results/day28/$out.log"
}

run qwen2.5:7b 5 local-7b
run qwen2.5:14b 5 local-14b
run qwen2.5:7b 20 local-7b-overflow

echo
echo "готово: results/day28/"
