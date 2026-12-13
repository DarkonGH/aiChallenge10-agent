#!/usr/bin/env bash
# Day30: hybrid router video from the real online and offline logs.
set -euo pipefail
cd "$(dirname "$0")/.."

OUT=video/day30-hybrid.mp4
LOG=/tmp/day30-video.log
CAST=/tmp/day30-video.cast
mkdir -p video

{
  echo "=== PROXY: облачный ключ только на сервере ==="
  cat results/day30/proxy.log
  echo
  echo "=== ONLINE: локально → проверка → облако ==="
  cat results/day30/online.log
  echo
  echo "=== OFFLINE: облако недоступно, только локальная модель ==="
  cat results/day30/offline.log
} > "$LOG"

python3 scripts/log_to_cast.py "$LOG" "$CAST" --line-delay 0.30
python3 scripts/render_cast.py \
  --cast "$CAST" --out "$OUT" \
  --title "День 30 · гибрид локально + облако" \
  --subtitle "правило в коде · проверка · эскалация · офлайн" \
  --cards testdata/day30/cards.json \
  --hold 5 --pace 1.15

ffprobe -v error \
  -show_entries format=duration,size \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
