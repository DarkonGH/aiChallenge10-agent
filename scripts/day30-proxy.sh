#!/usr/bin/env bash
# Day30: cloud proxy. Holds the real API key; the client gets only a local token.
set -euo pipefail
cd "$(dirname "$0")/.."

# The proxy is the only process that needs the cloud key and gateway headers.
if [ -z "${LLM_BASE_URL:-}" ] || [ -z "${OPENAI_API_KEY:-}" ] || [ -z "${LLM_EXTRA_HEADERS:-}" ]; then
  if [ -f "$HOME/.env" ]; then
    set -a
    # shellcheck disable=SC1090
    . "$HOME/.env"
    set +a
  fi
fi

ADDR="${DAY30_PROXY_ADDR:-127.0.0.1:8090}"
TOKEN="${DAY30_PROXY_TOKEN:-local-proxy}"
BIN="${BIN:-/tmp/day30-proxy}"

go build -o "$BIN" ./cmd/day30-proxy
exec "$BIN" \
  -addr "$ADDR" \
  -client-token "$TOKEN" \
  -upstream "${DAY30_PROXY_UPSTREAM:-${LLM_BASE_URL:-}}" \
  -upstream-key "${OPENAI_API_KEY:-}" \
  -upstream-headers "${LLM_EXTRA_HEADERS:-}" \
  "$@"
