#!/usr/bin/env bash
# Day29: one Q9 answer per model, each preceded by a model/params card.
set -euo pipefail
cd "$(dirname "$0")/.."

OUT=video/day29-q9-models.mp4
TMP=/tmp/day29-q9-video
mkdir -p "$TMP" video

slugs=(
  qwen25-7b-q4
  qwen25-14b-q4
  qwen25-14b-q8
  qwen25-32b-q3
  qwen3-8b-q4
  qwen3-14b-q4
)

titles=(
  "qwen2.5:7b Q4"
  "qwen2.5:14b Q4"
  "qwen2.5:14b Q8"
  "qwen2.5:32b Q3"
  "qwen3:8b Q4"
  "qwen3:14b Q4"
)

subs=(
  "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · Q9"
  "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · Q9"
  "Q8_0 · ctx 2048 · top-k 3 · predict 768 · Q9"
  "Q3_K_M · ctx 2048 · top-k 3 · predict 512 · Q9"
  "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · think=false · Q9"
  "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · think=false · Q9"
)

: > "$TMP/list.txt"

for i in "${!slugs[@]}"; do
  slug="${slugs[$i]}"
  txt="$TMP/$slug.txt"
  cast="$TMP/$slug.cast"
  seg="$TMP/$slug.mp4"

  python3 scripts/day29-q9-format.py "$slug" > "$txt"
  python3 scripts/log_to_cast.py "$txt" "$cast" --line-delay 0.12
  python3 scripts/render_cast.py \
    --cast "$cast" --out "$seg" \
    --title "${titles[$i]}" \
    --subtitle "${subs[$i]}" \
    --cards testdata/day29/empty-cards.json --hold 4 --pace 3

  echo "file '$seg'" >> "$TMP/list.txt"
done

ffmpeg -v error -y -f concat -safe 0 -i "$TMP/list.txt" -c copy "$OUT"

ffprobe -v error \
  -show_entries format=duration,size \
  -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
