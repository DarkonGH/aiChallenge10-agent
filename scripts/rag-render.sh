#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="${1:-/tmp/rag-day21.log}"
CAST=/tmp/rag-day21.cast
OUT="video/rag-сравнение-чанкинга-день-21.mp4"

if [ ! -s "$LOG" ]; then
  {
    echo "RAG · День 21 · Индексация документов"
    echo
    echo "Агент сам выбирает инструмент mcp-rag:"
    echo '  mcp_rag_index({paths:["accumul.pdf"], strategy:"structural", index:"accumul-structural"})'
    echo
    echo "Внутри mcp-rag:"
    echo "  1. extract  pdftotext -layout accumul.pdf"
    echo "  2. chunk    structural: заголовки/разделы; fixed: размер/overlap"
    echo "  3. embed    bge-m3, 1024 dims, локальный Ollama"
    echo "  4. save     JSON: documents + chunks + vectors + metadata"
    echo
    echo "Выбор стратегии:"
    echo "  structural → заголовки, section paths, сброс overlap на границе раздела"
    echo "  fixed      → только chunk_size/overlap, без заголовков"
    echo
    echo "Сохранены два индекса:"
    echo "  accumul-structural.json  210 chunks"
    echo "  accumul-fixed.json       203 chunks"
    echo
    python3 scripts/rag-chunk-report.py
  } | tee "$LOG"
fi

python3 scripts/log_to_cast.py "$LOG" "$CAST"
python3 scripts/render_cast.py \
  --cast "$CAST" \
  --out "$OUT" \
  --title "День 21 · RAG-индексация" \
  --subtitle "агент → mcp-rag → structural / fixed" \
  --cards testdata/shared/rag-cards.json

ffprobe -v error \
  -show_entries format=duration -show_entries stream=codec_name,width,height,r_frame_rate \
  -of default=noprint_wrappers=1 "$OUT"
