#!/usr/bin/env bash
# Day28 stage 3: strict JSON format and retry budget on the 10 control questions.
# Temperature 0 and a fixed seed make the retry count reproducible.
set -euo pipefail
cd "$(dirname "$0")/.."

INDEX="${RAG_INDEX:-$HOME/.local/share/goagent/rag/accumul-structural.json}"
if [ ! -f "$INDEX" ]; then
  echo "day28-format: индекс не найден: $INDEX" >&2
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
  *) echo "day28-format: OLLAMA_BASE_URL должен быть loopback, получено $OLLAMA_BASE_URL" >&2; exit 1 ;;
esac

curl -fsS --max-time 3 "$OLLAMA_BASE_URL/api/tags" >/dev/null

mkdir -p results/day28 bin
go build -o bin/day28-eval ./cmd/day28-eval

run() {
  local model="$1" out="$2"
  echo
  echo "=== $model · strict JSON · temp=0 seed=42 num_predict=768 ==="
  "$PWD/bin/day28-eval" \
    -index "$INDEX" \
    -questions testdata/day28-questions-15.json \
    -provider ollama \
    -model "$model" \
    -top-k 5 \
    -top-k-before 50 \
    -min-score 0.60 \
    -num-ctx 4096 \
    -num-predict 768 \
    -temperature 0 \
    -seed 42 \
    -schema-retries 2 \
    -out "results/day28/$out.json" 2>&1 | tee "results/day28/$out.log"
}

run qwen2.5:7b format-7b
run qwen2.5:14b format-14b

echo
echo "готово: results/day28/format-*.json"
