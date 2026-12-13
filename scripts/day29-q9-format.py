#!/usr/bin/env python3
"""Печатает Q9-ответ одной модели в виде читаемого консольного лога."""

import json
import os
import sys
import textwrap

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RES = os.path.join(ROOT, "results", "day29")

MODELS = {
    "qwen25-7b-q4": (
        "qwen2.5:7b",
        "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · temp 0",
    ),
    "qwen25-14b-q4": (
        "qwen2.5:14b",
        "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · temp 0",
    ),
    "qwen25-14b-q8": (
        "qwen2.5:14b-instruct-q8_0",
        "Q8_0 · ctx 2048 · top-k 3 · predict 768 · temp 0",
    ),
    "qwen25-32b-q3": (
        "qwen2.5:32b-instruct-q3_K_M",
        "Q3_K_M · ctx 2048 · top-k 3 · predict 512 · temp 0",
    ),
    "qwen3-8b-q4": (
        "qwen3:8b",
        "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · think=false",
    ),
    "qwen3-14b-q4": (
        "qwen3:14b",
        "Q4_K_M · ctx 2048 · top-k 3 · predict 768 · think=false",
    ),
}

ORDER = [
    "qwen25-7b-q4",
    "qwen25-14b-q4",
    "qwen25-14b-q8",
    "qwen25-32b-q3",
    "qwen3-8b-q4",
    "qwen3-14b-q4",
]


def raw_answer(result):
    raw = (result.get("raw") or "").strip()
    if not raw:
        return ""
    try:
        payload = json.loads(raw)
    except json.JSONDecodeError:
        return raw
    if isinstance(payload, dict) and isinstance(payload.get("answer"), str):
        return payload["answer"].strip()
    return raw


def main():
    slug = sys.argv[1] if len(sys.argv) > 1 else ""
    if slug not in MODELS:
        raise SystemExit(f"unknown slug: {slug}")
    model, params = MODELS[slug]
    path = os.path.join(RES, f"q9-{slug}.json")
    doc = json.load(open(path, encoding="utf-8"))
    result = doc["results"][0]
    question = result.get("question", "").strip()

    print("════════════════════════════════════════════════════════════")
    print(f"МОДЕЛЬ:    {model}")
    print(f"ПАРАМЕТРЫ: {params}")
    print("ЗАПРОС:    Q9 · AGM-аккумулятор и электролит")
    print("════════════════════════════════════════════════════════════")
    print()
    print(f"ВОПРОС: {question}")
    print()
    print("ОТВЕТ МОДЕЛИ:")
    answer = raw_answer(result) or result.get("answer", "")
    # The model often emits non-breaking spaces. textwrap treats them as part
    # of a word, so a whole paragraph becomes one unbreakable token and gets
    # clipped by the 146-column terminal.
    answer = (
        answer.replace("\u00a0", " ")
        .replace("\u202f", " ")
        .replace("\u2007", " ")
        .replace("\u2009", " ")
        .replace("\u200a", " ")
        .replace("\u200b", " ")
        .replace("\u205f", " ")
        .replace("\u3000", " ")
    )
    for line in answer.splitlines():
        if not line.strip():
            print()
            continue
        for wrapped in textwrap.wrap(
            line,
            width=110,
            break_long_words=True,
            break_on_hyphens=False,
        ):
            print(wrapped)
    print()
    print("ИСТОЧНИКИ:")
    for i, q in enumerate(result.get("quotes") or [], 1):
        section = q.get("section") or "—"
        page = q.get("page") or "—"
        chunk = q.get("chunk_id") or "—"
        text = (q.get("text") or "").replace("\n", " ")
        print(f"[{i}] {section} · стр. {page} · chunk {chunk}")
        quoted = f"«{text}»"
        for j, wrapped in enumerate(
            textwrap.wrap(
                quoted,
                width=106,
                break_long_words=True,
                break_on_hyphens=False,
            )
        ):
            print(("    " if j == 0 else "     ") + wrapped)
    print()
    schema = "OK" if result.get("schema_ok") else "FAIL"
    refused = "да" if result.get("refused") else "нет"
    lat = (result.get("elapsed_ms") or 0) / 1000.0
    tps = result.get("tok_per_sec") or 0
    print(
        f"МЕТРИКИ: schema={schema} · попыток={result.get('attempts', 0)} · "
        f"ретраев={result.get('retries', 0)} · refused={refused}"
    )
    print(f"         {lat:.1f} с · {result.get('total_completion_tokens', 0)} ток. · {tps:.1f} tok/s")
    if result.get("error"):
        print(f"ОШИБКА:  {result['error']}")
    print()


if __name__ == "__main__":
    main()
