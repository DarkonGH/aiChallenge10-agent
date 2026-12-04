#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="${1:-/tmp/day23-final.log}"
CAST=/tmp/day23.cast
OUT="video/rag-сравнение-день-23.mp4"

if [ ! -s "$LOG" ]; then
  echo "нет лога: $LOG" >&2
  exit 1
fi

python3 scripts/log_to_cast.py "$LOG" "$CAST"
python3 scripts/render_cast.py --cast "$CAST" --out "$OUT" \
  --title "День 23 · RAG-сравнение" \
  --subtitle "фильтр · лексика · rewrite · 2 индекса" \
  --cards testdata/day23-cards.json

ffprobe -v error -show_entries format=duration,size \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
