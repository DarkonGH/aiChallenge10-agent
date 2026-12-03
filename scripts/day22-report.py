#!/usr/bin/env python3
"""Печать отчёта day22 RAG evaluation из /tmp/rag-eval.json."""

import json
import sys

path = sys.argv[1] if len(sys.argv) > 1 else "/tmp/rag-eval.json"
data = json.load(open(path, encoding="utf-8"))
rows = data.get("results") or []

print("RAG evaluation · day 22")
print("10 контрольных вопросов · accumul.pdf")
print()
print(f"{'#':>2}  {'RAG':<4} {'no-RAG':<6} {'hit':<4} вопрос")
for row in rows:
    rag = "ok" if row.get("rag_correct") else "FAIL"
    no = "ok" if row.get("no_rag_correct") else "FAIL"
    hit = "ok" if row.get("retrieval_hit") else "miss"
    print(f"{row.get('id', 0):>2}  {rag:<4} {no:<6} {hit:<4} {row.get('question', '')}")

print()
print(f"RAG correct:     {data.get('rag_correct', 0)}/{data.get('questions', len(rows))}")
print(f"no-RAG correct:  {data.get('no_rag_correct', 0)}/{data.get('questions', len(rows))}")
print(f"retrieval hits:  {data.get('retrieval_hits', 0)}/{data.get('questions', len(rows))}")
print(f"search miss:     {data.get('search_miss', 0)}")
print(f"generation miss: {data.get('generation_miss', 0)}")
print()
print("Ошибки: search miss — не нашёлся нужный чанк;")
print("generation miss — чанк найден, но ответ неверный.")
