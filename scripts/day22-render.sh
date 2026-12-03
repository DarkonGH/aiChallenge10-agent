#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="${1:-/tmp/day22-report.log}"
CAST=/tmp/day22.cast
OUT="video/rag-оценка-день-22.mp4"

if [ ! -s "$LOG" ]; then
  python3 scripts/day22-report.py /tmp/rag-eval.json | tee "$LOG"
fi

python3 scripts/log_to_cast.py "$LOG" "$CAST"
python3 scripts/render_cast.py \
  --cast "$CAST" \
  --out "$OUT" \
  --title "День 22 · RAG-оценка" \
  --subtitle "10 вопросов · RAG vs no-RAG" \
  --cards testdata/day22-cards.json

ffprobe -v error \
  -show_entries format=duration -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
