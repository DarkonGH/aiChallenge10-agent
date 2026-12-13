#!/usr/bin/env bash
# Day29: quantization/size matrix on the same 10 control questions.
set -euo pipefail
cd "$(dirname "$0")/.."

export OLLAMA_BASE_URL=http://127.0.0.1:11434
export EMBEDDING_BASE_URL=http://127.0.0.1:11434/v1
export EMBEDDING_MODEL=bge-m3
export EMBEDDING_API_KEY=ollama
unset LLM_BASE_URL LLM_MODEL LLM_EXTRA_HEADERS LLM_SUMMARY_BASE_URL LLM_SUMMARY_MODEL LLM_SUMMARY_API_KEY LLM_INVARIANT_MODEL OPENAI_API_KEY || true

INDEX="${RAG_INDEX:-$HOME/.local/share/goagent/rag/accumul-structural.json}"
mkdir -p results/day29
python3 - <<'PY'
import json
qs = json.load(open('testdata/day28/questions-15.json', encoding='utf-8'))
out = [q for q in qs if q.get('kind', 'control') == 'control'][:10]
json.dump(out, open('/tmp/day29-control10.json', 'w', encoding='utf-8'), ensure_ascii=False, indent=2)
print('control questions:', [q['id'] for q in out])
PY

run() {
  local slug="$1" model="$2" predict="$3"
  echo "=== $slug · $model · predict=$predict ==="
  ./bin/day28-eval \
    -provider ollama -model "$model" \
    -index "$INDEX" -questions /tmp/day29-control10.json \
    -top-k 3 -top-k-before 50 -min-score 0.60 \
    -context-mode full -num-ctx 2048 -num-predict "$predict" \
    -temperature 0 -seed 42 -schema-retries 2 \
    -prompt-mode strict \
    -out "results/day29/matrix-$slug.json" \
    > "results/day29/matrix-$slug.log" 2>&1 &
  local pid=$!
  sleep 45
  {
    date
    echo '--- ollama ps ---'
    ollama ps || true
    echo '--- swap ---'
    sysctl vm.swapusage || true
  } > "results/day29/matrix-$slug.mem"
  wait "$pid"
}

run qwen25-7b-q4 qwen2.5:7b 768
run qwen25-14b-q4 qwen2.5:14b 768
run qwen25-14b-q8 qwen2.5:14b-instruct-q8_0 768
run qwen25-32b-q3 qwen2.5:32b-instruct-q3_K_M 512
