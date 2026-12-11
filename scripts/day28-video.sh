#!/usr/bin/env bash
# Render the Day28 video from a captured log and result cards.
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="${1:-/tmp/day28-video.log}"
CAST=/tmp/day28.cast
OUT=video/day28-local-rag.mp4
mkdir -p video

python3 scripts/log_to_cast.py "$LOG" "$CAST" --line-delay 0.12
python3 scripts/render_cast.py \
  --cast "$CAST" --out "$OUT" \
  --title "День 28 · локальная LLM + RAG" \
  --subtitle "10 вопросов · формат · контекст · ловушки · сравнение с облаком" \
  --cards testdata/day28-cards.json \
  --hold 5

ffprobe -v error \
  -show_entries format=duration,size \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
