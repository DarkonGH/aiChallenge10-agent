#!/usr/bin/env bash
# Собирает видео дня 20 из лога прогона.
set -euo pipefail
cd "$(dirname "$0")/.."

LOG=${LOG:-/tmp/day20-demo.log}
CAST=${CAST:-/tmp/day20-demo.cast}
OUT=${OUT:-video/оркестрация-mcp-день-20.mp4}

python3 scripts/log_to_cast.py "$LOG" "$CAST"
python3 scripts/render_cast.py \
  --cast "$CAST" \
  --out "$OUT" \
  --title "День 20 · Оркестрация MCP" \
  --subtitle "несколько серверов → один список → маршрутизация" \
  --cards testdata/day20-cards.json

ffprobe -v error -select_streams v:0 \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -show_entries format=duration \
  -of default=noprint_wrappers=1 "$OUT"
