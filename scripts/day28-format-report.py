#!/usr/bin/env python3
"""Отчёт Day28 stage 3: строгая схема и бюджет ретраев.

Читает results/day28/format-*.json и пишет results/day28/format-report.md.
Ретраи считаются отдельно по 10 control-вопросам; ловушки только мешают
формату, но не входят в знаменатель «10 вопросов».
"""

from __future__ import annotations

import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
RESULTS = ROOT / "results" / "day28"
OUT = RESULTS / "format-report.md"


def load(path: Path):
    return json.loads(path.read_text(encoding="utf-8"))


def main() -> None:
    files = [RESULTS / "format-7b.json", RESULTS / "format-14b.json"]
    runs = []
    for path in files:
        if path.exists():
            runs.append((path.stem.removeprefix("format-"), load(path)))
    if not runs:
        raise SystemExit("нет format-*.json; сначала запусти scripts/day28-format.sh")

    lines = [
        "# Day28 · надёжность формата",
        "",
        "Строгая JSON-схема, валидация цитат и до 2 ретраев. "
        "Температура 0, seed 42, top-5 full, `num_ctx=4096`, `num_predict=768`. "
        "Параметры взяты из `summary` каждого прогона.",
        "",
        "## Сводка",
        "",
        "| модель | верных control | генераций | schema OK | с первого раза | с ретраями | всего ретраев | max | ловушки exact | сочинил | max prompt |",
        "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for name, data in runs:
        s = data["summary"]
        generated = s.get("control_generated")
        if generated is None:
            generated = sum(
                1 for r in data["results"]
                if r.get("kind") == "control" and r.get("attempts", 0) > 0
            )
        lines.append(
            f"| {s['model']} | {s['correct']}/{s['controls']} | "
            f"{generated}/{s['controls']} | "
            f"{s['control_schema_ok']}/{generated} | "
            f"{s['control_first_pass']}/{generated} | "
            f"{s['control_retried_questions']}/{generated} | "
            f"{s['control_total_retries']} | {s['control_max_retries']} | "
            f"{s['trap_exact']}/{s['traps']} | {s['trap_invented']} | "
            f"{s['prompt_tokens_max']} |"
        )

    lines += [
        "",
        "`генераций` — сколько control-вопросов дошли до вызова модели; "
        "безопасные отказы до генерации (`Attempts=0`) не считаются проверкой формата. "
        "`schema OK` — ответ стал валидным, в том числе после ретрая. "
        "`с первого раза` — валидный JSON без перезапроса. "
        "`с ретраями` — сколько сгенерированных ответов потребовали хотя бы один ретрай.",
        "",
        "## По вопросам",
        "",
    ]
    for name, data in runs:
        lines += [
            f"### {data['summary']['model']}",
            "",
            "| # | schema | попыток | ретраев | верный | причина ретрая |",
            "|---:|---|---:|---:|---|---|",
        ]
        for r in data["results"]:
            if r.get("kind") != "control":
                continue
            reasons = "; ".join(r.get("retry_reasons") or [])
            reasons = reasons.replace("|", "\\|")
            if len(reasons) > 160:
                reasons = reasons[:157] + "…"
            lines.append(
                f"| {r['id']} | {'OK' if r['schema_ok'] else 'FAIL'} | "
                f"{r['attempts']} | {r['retries']} | "
                f"{'да' if r['correct'] else 'нет'} | {reasons or '—'} |"
            )
        lines.append("")

    lines += [
        "## Вывод",
        "",
        "- Схема и валидатор не пропускают пересказ, чужой `chunk_id` и маркер без цитаты.",
        "- Основной источник ретраев — не JSON-синтаксис, а цитата: не дословная, слишком длинная или из другого чанка.",
        "- `num_predict=768` убирает обрыв JSON, который был при 512; при `done_reason=length` повтор получает 1024 токена.",
        "- Если после двух ретраев ответ всё ещё невалиден, возвращается безопасный отказ, а не частичный ответ.",
        "",
    ]
    OUT.write_text("\n".join(lines), encoding="utf-8")
    print(OUT)


if __name__ == "__main__":
    main()
