#!/usr/bin/env bash
# Day29: context-window matrix on qwen2.5:14b Q8.
set -euo pipefail
cd "$(dirname "$0")/.."

export OLLAMA_BASE_URL="${OLLAMA_BASE_URL:-http://127.0.0.1:11434}"
export EMBEDDING_BASE_URL="${EMBEDDING_BASE_URL:-http://127.0.0.1:11434/v1}"
export EMBEDDING_MODEL="${EMBEDDING_MODEL:-bge-m3}"
export EMBEDDING_API_KEY="${EMBEDDING_API_KEY:-ollama}"
unset LLM_BASE_URL LLM_MODEL LLM_EXTRA_HEADERS LLM_SUMMARY_BASE_URL LLM_SUMMARY_MODEL LLM_SUMMARY_API_KEY LLM_INVARIANT_MODEL OPENAI_API_KEY 2>/dev/null || true

python3 - <<'PY'
import json
qs=json.load(open('testdata/day28-questions-15.json',encoding='utf-8'))
json.dump([q for q in qs if q.get('kind')=='control'], open('/tmp/day29-control10.json','w',encoding='utf-8'), ensure_ascii=False, indent=2)
PY

run() {
  local ctx="$1"
  local tag="ctx-${ctx}"
  ./bin/day28-eval \
    -provider ollama -model qwen2.5:14b-instruct-q8_0 \
    -index "$HOME/.local/share/goagent/rag/accumul-structural.json" \
    -questions /tmp/day29-control10.json \
    -top-k 2 -top-k-before 50 -min-score 0.60 \
    -context-mode full -num-ctx "$ctx" -num-predict 768 \
    -temperature 0 -seed 42 -schema-retries 2 -prompt-mode strict \
    -out "results/day29/context-${ctx}.json" > "results/day29/context-${ctx}.log" 2>&1 &
  local pid=$!
  sleep 45
  {
    date
    echo '--- ollama ps ---'
    ollama ps || true
    echo '--- swap ---'
    sysctl vm.swapusage || true
  } > "results/day29/context-${ctx}.mem"
  wait "$pid"
  echo "done $tag"
}

for ctx in 1024 2048 4096 8192; do run "$ctx"; done
