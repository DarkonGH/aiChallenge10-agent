#!/usr/bin/env bash
# Day28: compare the same RAG+strict-schema pipeline with the cloud model.
set -euo pipefail
cd "$(dirname "$0")/.."

if [ -z "${LLM_BASE_URL:-}" ] || [ -z "${OPENAI_API_KEY:-}" ]; then
  if [ -f "$HOME/.env" ]; then
    set -a
    # shellcheck disable=SC1090
    . "$HOME/.env"
    set +a
  fi
fi

: "${LLM_BASE_URL:?LLM_BASE_URL is required}"
: "${OPENAI_API_KEY:?OPENAI_API_KEY is required}"
: "${LLM_MODEL:?LLM_MODEL is required}"

export RAG_INDEX="${RAG_INDEX:-$HOME/.local/share/goagent/rag/accumul-structural.json}"
export EMBEDDING_BASE_URL="${EMBEDDING_BASE_URL:-http://127.0.0.1:11434/v1}"
export EMBEDDING_MODEL="${EMBEDDING_MODEL:-bge-m3}"
export EMBEDDING_API_KEY="${EMBEDDING_API_KEY:-ollama}"

mkdir -p results/day28
go build -o bin/day28-eval ./cmd/day28-eval

echo "cloud: $LLM_MODEL @ $LLM_BASE_URL"
./bin/day28-eval \
  -provider openai \
  -model "$LLM_MODEL" \
  -index "$RAG_INDEX" \
  -questions testdata/day28-questions-15.json \
  -top-k 5 -top-k-before 50 -min-score 0.60 \
  -context-mode full \
  -num-ctx 4096 -num-predict 8192 \
  -temperature 0 -seed 42 \
  -schema-retries 2 \
  -out results/day28/cloud.json 2>&1 | tee results/day28/cloud.log
