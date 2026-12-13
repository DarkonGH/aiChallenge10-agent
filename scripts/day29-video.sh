#!/usr/bin/env bash
# Day29: quant / context / prompt optimization summary.
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="${1:-/tmp/day29-video.log}"
CAST=/tmp/day29.cast
OUT=video/day29-local-llm.mp4
mkdir -p video

python3 scripts/log_to_cast.py "$LOG" "$CAST" --line-delay 0.18
python3 scripts/render_cast.py \
  --cast "$CAST" --out "$OUT" \
  --title "День 29 · оптимизация локальной LLM" \
  --subtitle "квантование · контекст · prompt · выбор конфигурации" \
  --cards testdata/day29/cards.json \
  --hold 5 --pace 1.35

ffprobe -v error \
  -show_entries format=duration,size \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
