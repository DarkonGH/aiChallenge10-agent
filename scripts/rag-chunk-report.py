#!/usr/bin/env python3
"""Сравнивает structural и fixed индексы RAG по размеру и разрывам."""

import json
import re
import statistics
import sys

PATHS = {
    "structural": "/Users/dpetrov/.local/share/goagent/rag/accumul-structural.json",
    "fixed": "/Users/dpetrov/.local/share/goagent/rag/accumul-fixed.json",
}
TERMINAL = ".!?…:;"
LOWER = re.compile(r"^[a-zа-яё]")
LIST = re.compile(r"^\s*(?:\d+[.)]|[-*•])\s+")
TABLE = re.compile(r"\S(?: {2,}|\t+)\S")


def table_like(text: str) -> bool:
    lines = [line for line in text.splitlines() if line.strip()]
    hits = sum(1 for line in lines if len(TABLE.findall(line)) >= 2)
    return hits >= 2


def heading_only(chunk: dict) -> bool:
    text = chunk.get("text", "").strip()
    section = chunk.get("section", "").strip()
    return bool(section and text and len(text) <= 90 and text == section)


def analyze(path: str) -> dict:
    with open(path, encoding="utf-8") as f:
        data = json.load(f)
    chunks = data["chunks"]
    lengths = [len(c.get("text", "")) for c in chunks]
    starts_lower = 0
    broken_sentence = 0
    table_chunks = 0
    table_breaks = 0
    list_breaks = 0
    contextless = 0
    for i, chunk in enumerate(chunks):
        text = chunk.get("text", "").strip()
        if LOWER.match(text):
            starts_lower += 1
        if heading_only(chunk):
            contextless += 1
        if i and chunks[i - 1].get("section") == chunk.get("section"):
            prev = chunks[i - 1].get("text", "").rstrip()
            if prev and prev[-1] not in TERMINAL and LOWER.match(text):
                broken_sentence += 1
        if table_like(text):
            table_chunks += 1
            if i + 1 < len(chunks) and table_like(chunks[i + 1].get("text", "")):
                table_breaks += 1
        if i and LIST.search(text) and not LIST.search(chunks[i - 1].get("text", "")):
            list_breaks += 1
    return {
        "documents": len(data.get("documents", [])),
        "chunks": len(chunks),
        "strategy": data.get("chunking", {}).get("strategy", ""),
        "min": min(lengths) if lengths else 0,
        "median": round(statistics.median(lengths), 1) if lengths else 0,
        "max": max(lengths) if lengths else 0,
        "avg": round(sum(lengths) / len(lengths), 1) if lengths else 0,
        "starts_lower": starts_lower,
        "broken_sentence": broken_sentence,
        "table_chunks": table_chunks,
        "table_breaks": table_breaks,
        "list_breaks": list_breaks,
        "contextless": contextless,
    }


def main() -> int:
    results = {name: analyze(path) for name, path in PATHS.items()}
    print("RAG chunking: accumul.pdf · bge-m3 · 1000/320")
    print("")
    print(f"{'метрика':32} {'structural':>12} {'fixed':>12}")
    rows = [
        ("чаков", "chunks"),
        ("мин / медиана / макс", None),
        ("средний размер", "avg"),
        ("начинаются со строчной", "starts_lower"),
        ("разрыв предложения", "broken_sentence"),
        ("табличных чанков", "table_chunks"),
        ("разрыв таблицы", "table_breaks"),
        ("разрыв списка", "list_breaks"),
        ("без контекста", "contextless"),
    ]
    for label, key in rows:
        s, f = results["structural"], results["fixed"]
        if key is None:
            print(f"{label:32} {s['min']:4}/{s['median']:4}/{s['max']:<5} "
                  f"{f['min']:4}/{f['median']:4}/{f['max']:<5}")
        else:
            print(f"{label:32} {s[key]:>12} {f[key]:>12}")
    print("")
    print("structural: секции по заголовкам, overlap сбрасывается на границе секции")
    print("fixed: только размер/overlap; границы не знают о заголовках")
    out = "/tmp/rag-chunk-report.json"
    with open(out, "w", encoding="utf-8") as f:
        json.dump(results, f, ensure_ascii=False, indent=2)
    print(f"json: {out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
