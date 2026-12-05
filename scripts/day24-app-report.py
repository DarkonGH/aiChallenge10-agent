#!/usr/bin/env python3
"""Отчёт по app-прогону day24: goagent, не rag-ask."""

import json
import sys

PATH = sys.argv[1] if len(sys.argv) > 1 else "/tmp/day24-app-results.json"
data = json.load(open(PATH, encoding="utf-8"))
qs = [r for r in data if r.get("kind") == "q"]
traps = [r for r in data if r.get("kind") == "trap"]

print("Day24 · app-прогон goagent")
print("10 вопросов + 5 ловушек · один rag_search на вопрос")
print()
print(f"{'#':>3} {'quotes':>6} {'found':>5} {'miss':>4} {'block':>5}")
total = found = missing = 0
for r in qs:
    n = len(r.get("quotes") or [])
    total += n
    found += r.get("found", 0)
    missing += r.get("missing", 0)
    print(f"{r['id']:>3} {n:>6} {r.get('found', 0):>5} {r.get('missing', 0):>4} {str(r.get('has_block')):>5}")

print()
print(f"ответов с источниками: {sum(1 for r in qs if r.get('quotes'))}/{len(qs)}")
print(f"ответов с цитатами:    {sum(1 for r in qs if r.get('quotes'))}/{len(qs)}")
print(f"ответов с блоком:      {sum(1 for r in qs if r.get('has_block'))}/{len(qs)}")
print(f"цитат всего:           {total}")
print(f"цитат найдено дословно:{found}")
print(f"цитат не найдено:      {missing}")
if total:
    print(f"доля не найденных:     {missing / total:.1%}")

print()
exact = sum(1 for r in traps if r.get("class") == "exact")
explicit = sum(1 for r in traps if r.get("class") == "explicit")
invented = sum(1 for r in traps if r.get("class") == "invented")
print(f"ловушки: ровно «Не знаю»: {exact}/{len(traps)}")
print(f"ловушки: явно нет данных: {exact + explicit}/{len(traps)}")
print(f"ловушки: частичный ответ: {explicit}/{len(traps)}")
print(f"ловушки: сочинил:         {invented}/{len(traps)}")
print(f"доля сочинённых:          {invented / len(traps):.1%}" if traps else "доля сочинённых: 0%")
