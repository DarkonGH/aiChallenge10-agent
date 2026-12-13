#!/usr/bin/env bash
# Day30: local-first hybrid router. online / offline / all-cloud runs.
set -euo pipefail
cd "$(dirname "$0")/.."

MODE="${1:-online}"
BIN="${BIN:-/tmp/day30-hybrid}"
mkdir -p results/day30
go build -o "$BIN" ./cmd/day30-hybrid

case "$MODE" in
  online)
    "$BIN" \
      -requests testdata/day30/requests.json \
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
    "$BIN" \
      -requests testdata/day30/requests.json \
      -all-cloud \
      -out results/day30/all-cloud.json \
      -log results/day30/all-cloud.log
    ;;
  *)
    echo "usage: $0 [online|offline|all-cloud]" >&2
    exit 2
    ;;
esac
