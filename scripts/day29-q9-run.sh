#!/usr/bin/env bash
# Day29: run Q9 through every local candidate and save the answer JSON.
set -euo pipefail
cd "$(dirname "$0")/.."

export OLLAMA_BASE_URL=http://127.0.0.1:11434
export EMBEDDING_BASE_URL=http://127.0.0.1:11434/v1
export EMBEDDING_MODEL=bge-m3
export EMBEDDING_API_KEY=ollama
unset LLM_BASE_URL LLM_MODEL LLM_EXTRA_HEADERS LLM_SUMMARY_BASE_URL \
  LLM_SUMMARY_MODEL LLM_SUMMARY_API_KEY LLM_INVARIANT_MODEL OPENAI_API_KEY || true

mkdir -p results/day29
python3 - <<'PY'
import json
qs = json.load(open('testdata/day28-questions-15.json', encoding='utf-8'))
q = [x for x in qs if x['id'] == '9']
if len(q) != 1:
    raise SystemExit('Q9 not found')
json.dump(q, open('/tmp/day29-q9.json', 'w', encoding='utf-8'), ensure_ascii=False, indent=2)
PY

COMMON=(
  -provider ollama
  -index "$HOME/.local/share/goagent/rag/accumul-structural.json"
  -questions /tmp/day29-q9.json
  -top-k 3 -top-k-before 50 -min-score 0.60
  -context-mode full -num-ctx 2048
  -temperature 0 -seed 42 -schema-retries 2
)

run_one() {
  local model="$1" slug="$2" predict="$3"; shift 3
  echo "=== $model ==="
  ./bin/day28-eval "${COMMON[@]}" \
    -model "$model" -num-predict "$predict" "$@" \
    -out "results/day29/q9-$slug.json" \
    > "results/day29/q9-$slug.log" 2>&1
  echo "done: results/day29/q9-$slug.json"
}

run_one "qwen2.5:7b" "qwen25-7b-q4" 768
run_one "qwen2.5:14b" "qwen25-14b-q4" 768
run_one "qwen2.5:14b-instruct-q8_0" "qwen25-14b-q8" 768
run_one "qwen2.5:32b-instruct-q3_K_M" "qwen25-32b-q3" 512
run_one "qwen3:8b" "qwen3-8b-q4" 768 -no-think
run_one "qwen3:14b" "qwen3-14b-q4" 768 -no-think

echo
echo "готово: results/day29/q9-*.json"
