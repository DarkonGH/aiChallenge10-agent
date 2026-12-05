#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="${1:-/tmp/day24-report.log}"
CAST=/tmp/day24.cast
OUT="video/rag-цитаты-день-24.mp4"

if [ ! -s "$LOG" ]; then
  echo "нет лога: $LOG" >&2
  exit 1
fi

python3 scripts/log_to_cast.py "$LOG" "$CAST"
python3 scripts/render_cast.py --cast "$CAST" --out "$OUT" \
  --title "День 24 · цитаты и источники" \
  --subtitle "10 вопросов · 5 ловушек · дословная сверка" \
  --cards testdata/day24-cards.json

ffprobe -v error -show_entries format=duration,size \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
