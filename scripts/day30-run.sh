#!/usr/bin/env bash
# Day30: local-first hybrid router. online / offline / all-cloud / interactive.
set -euo pipefail
cd "$(dirname "$0")/.."

# Interactive mode needs the same cloud credentials and gateway headers as the
# main run.sh. Source ~/.env when any of them is missing, not only base/key:
# a shell may already export LLM_BASE_URL/OPENAI_API_KEY but not the
# x-opencode-session header from LLM_EXTRA_HEADERS.
if [ "${DAY30_SKIP_ENV:-}" != "1" ]; then
  if [ -z "${LLM_BASE_URL:-}" ] || [ -z "${OPENAI_API_KEY:-}" ] || [ -z "${LLM_EXTRA_HEADERS:-}" ]; then
    if [ -f "$HOME/.env" ]; then
      set -a
      # shellcheck disable=SC1090
      . "$HOME/.env"
      set +a
    fi
  fi
fi

MODE="${1:-online}"
BIN="${BIN:-/tmp/day30-hybrid}"
mkdir -p results/day30
go build -o "$BIN" ./cmd/day30-hybrid

PROXY_URL="${DAY30_PROXY_URL:-http://127.0.0.1:8090}"
PROXY_TOKEN="${DAY30_PROXY_TOKEN:-local-proxy}"

cloud_env_ready() {
  [ -n "${LLM_BASE_URL:-}" ] && [ -n "${OPENAI_API_KEY:-}" ] && [ -n "${LLM_EXTRA_HEADERS:-}" ]
}

start_proxy() {
  if curl -fsS --max-time 1 "$PROXY_URL/healthz" >/dev/null 2>&1; then
    echo "day30: используется уже запущенный прокси $PROXY_URL" >&2
    PROXY_PID=""
    return 0
  fi
  PROXY_BIN="${PROXY_BIN:-/tmp/day30-proxy}" \
    scripts/day30-proxy.sh >results/day30/proxy.log 2>&1 &
  PROXY_PID=$!
  trap 'if [ -n "${PROXY_PID:-}" ]; then kill "$PROXY_PID" 2>/dev/null || true; wait "$PROXY_PID" 2>/dev/null || true; fi' EXIT
  for _ in $(seq 1 100); do
    if curl -fsS --max-time 1 "$PROXY_URL/healthz" >/dev/null 2>&1; then
      return 0
    fi
    if ! kill -0 "$PROXY_PID" 2>/dev/null; then
      echo "day30: прокси не запустился:" >&2
      cat results/day30/proxy.log >&2
      return 1
    fi
    sleep 0.1
  done
  echo "day30: прокси не отвечает на $PROXY_URL/healthz" >&2
  return 1
}

case "$MODE" in
  online)
    start_proxy || exit 1
    env -u LLM_BASE_URL -u OPENAI_API_KEY -u LLM_EXTRA_HEADERS "$BIN" \
      -requests testdata/day30/requests.json \
      -cloud-url "$PROXY_URL/v1" \
      -cloud-key "$PROXY_TOKEN" \
      -out results/day30/online.json \
      -log results/day30/online.log
    ;;
  offline)
    "$BIN" \
      -requests testdata/day30/requests.json \
      -offline \
      -out results/day30/offline.json \
      -log results/day30/offline.log
    ;;
  all-cloud)
    start_proxy || exit 1
    env -u LLM_BASE_URL -u OPENAI_API_KEY -u LLM_EXTRA_HEADERS "$BIN" \
      -requests testdata/day30/requests.json \
      -all-cloud \
      -cloud-url "$PROXY_URL/v1" \
      -cloud-key "$PROXY_TOKEN" \
      -out results/day30/all-cloud.json \
      -log results/day30/all-cloud.log
    ;;
  proxy)
    start_proxy || exit 1
    env -u LLM_BASE_URL -u OPENAI_API_KEY -u LLM_EXTRA_HEADERS "$BIN" \
      -requests testdata/day30/requests.json \
      -cloud-url "$PROXY_URL/v1" \
      -cloud-key "$PROXY_TOKEN" \
      -out results/day30/online-proxy.json \
      -log results/day30/online-proxy.log
    ;;
  proxy-interactive)
    shift
    start_proxy || exit 1
    env -u LLM_BASE_URL -u OPENAI_API_KEY -u LLM_EXTRA_HEADERS "$BIN" \
      -interactive \
      -cloud-url "$PROXY_URL/v1" \
      -cloud-key "$PROXY_TOKEN" \
      "$@"
    ;;
  interactive)
    shift
    offline=0
    for arg in "$@"; do
      [ "$arg" = "-offline" ] && offline=1
    done
    if [ "$offline" -eq 0 ]; then
      start_proxy || exit 1
    elif cloud_env_ready; then
      # Keep /online usable in an offline REPL: the proxy is local and does
      # not touch the network until a request actually escalates.
      start_proxy || echo "day30: прокси не поднялся; offline-режим продолжит работать, /online будет недоступен" >&2
    else
      echo "day30: облачные переменные не заданы; offline-режим работает, /online будет недоступен" >&2
    fi
    env -u LLM_BASE_URL -u OPENAI_API_KEY -u LLM_EXTRA_HEADERS "$BIN" \
      -interactive \
      -cloud-url "$PROXY_URL/v1" \
      -cloud-key "$PROXY_TOKEN" \
      "$@"
    ;;
  *)
    echo "usage: $0 [online|offline|all-cloud|proxy|proxy-interactive|interactive] [flags for interactive]" >&2
    exit 2
    ;;
esac
