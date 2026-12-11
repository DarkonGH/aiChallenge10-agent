#!/usr/bin/env python3
"""Сводка Day28: локальные 7b/14b и облачная модель на одном retrieval."""

import json
import os
import statistics

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RES = os.path.join(ROOT, "results", "day28")


def load(name):
    path = os.path.join(RES, name)
    if not os.path.exists(path):
        raise SystemExit(f"нет файла: {path}")
    return json.load(open(path, encoding="utf-8"))


def control_rows(doc):
    return [
        r for r in doc.get("results", [])
        if r.get("kind", "control") != "trap"
    ]


def stats(doc):
    rows = control_rows(doc)
    generated = [r for r in rows if r.get("attempts", 0) > 0]
    ok = [r for r in generated if r.get("schema_ok")]
    first = [r for r in ok if r.get("retries", 0) == 0]
    retried = [r for r in generated if r.get("retries", 0) > 0]
    retries = sum(r.get("retries", 0) for r in generated)
    elapsed = [r.get("elapsed_ms", 0) for r in rows if r.get("elapsed_ms")]
    tps = []
    for r in rows:
        ms = r.get("elapsed_ms", 0)
        tok = r.get("total_completion_tokens") or r.get("completion_tokens") or 0
        if ms and tok:
            tps.append(tok / (ms / 1000.0))
    traps = [r for r in doc.get("results", []) if r.get("kind") == "trap"]
    exact = sum(1 for r in traps if r.get("trap_class") == "exact")
    explicit = sum(1 for r in traps if r.get("trap_class") == "explicit")
    invented = sum(1 for r in traps if r.get("trap_class") == "invented")
    return {
        "model": doc.get("summary", {}).get("model", "?"),
        "provider": doc.get("summary", {}).get("provider", "?"),
        "correct": sum(1 for r in rows if r.get("correct")),
        "controls": len(rows),
        "generated": len(generated),
        "schema_ok": len(ok),
        "first_pass": len(first),
        "retried": len(retried),
        "retries": retries,
        "max_retries": max((r.get("retries", 0) for r in generated), default=0),
        "traps": len(traps),
        "trap_exact": exact,
        "trap_explicit": explicit,
        "trap_invented": invented,
        "elapsed_avg": statistics.mean(elapsed) if elapsed else 0,
        "elapsed_median": statistics.median(elapsed) if elapsed else 0,
        "elapsed_max": max(elapsed) if elapsed else 0,
        "tok_per_sec": statistics.mean(tps) if tps else 0,
        "prompt_max": doc.get("summary", {}).get("prompt_tokens_max", 0),
        "truncated": doc.get("summary", {}).get("truncated", 0),
    }


def fmt_ms(ms):
    return f"{ms/1000:.1f} с" if ms else "—"


def table(rows):
    out = []
    out.append("| Модель | Верных | Schema OK | С первого раза | Ретраи | Ловушки exact | Сочинил | Среднее | Медиана | tok/s |")
    out.append("|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for s in rows:
        out.append(
            f"| {s['model']} | {s['correct']}/{s['controls']} | "
            f"{s['schema_ok']}/{s['generated']} | {s['first_pass']}/{s['generated']} | "
            f"{s['retries']} | {s['trap_exact']}/{s['traps']} | "
            f"{s['trap_invented']}/{s['traps']} | {fmt_ms(s['elapsed_avg'])} | "
            f"{fmt_ms(s['elapsed_median'])} | {s['tok_per_sec']:.1f} |"
        )
    return "\n".join(out)


def main():
    local7 = stats(load("format-7b.json"))
    local14 = stats(load("format-14b.json"))
    cloud = stats(load("cloud.json"))

    lines = [
        "# Day28 · локальная и облачная модель",
        "",
        "Один и тот же индекс Дня 21, `hybrid+filter`, top-5 full, cached rewrite, "
        "строгая JSON-схема и один валидатор. У локальных моделей "
        "`temperature=0`, `seed=42`, `num_predict=768`; у облачной reasoning-модели "
        "`max_tokens=8192`, иначе рассуждения съедают весь лимит до ответа.",
        "",
        table([local7, local14, cloud]),
        "",
        "## Что считать",
        "",
        "- **Верных** — keyword-метрика по 10 control-вопросам; она даёт ложные плюсы "
        "(Q2: 12.6 В вместо номинала 12 В) и ложные минусы из-за словоформ.",
        "- **Schema OK** — сколько ответов прошли JSON-схему и проверку цитат.",
        "- **С первого раза** — schema OK без ретрая.",
        "- **Ретраи** — суммарное число повторных генераций на 10 control.",
        "- **Скорость** — end-to-end по 10 control: retrieval + генерация + возможные ретраи; "
        "ловушки в среднее не входят.",
        "",
        "## По вопросам",
        "",
        "| # | 7b schema/retries | 14b schema/retries | cloud schema/retries | 7b correct | 14b correct | cloud correct |",
        "|---|---|---|---|---|---|---|",
    ]

    docs = [load("format-7b.json"), load("format-14b.json"), load("cloud.json")]
    by = []
    for doc in docs:
        by.append({str(r.get("id")): r for r in doc.get("results", []) if r.get("kind", "control") != "trap"})
    ids = sorted(by[0], key=lambda x: int(x) if x.isdigit() else 999)
    for qid in ids:
        cells = []
        for d in by:
            r = d.get(qid, {})
            cells.append(f"{'ok' if r.get('schema_ok') else 'fail'}/{r.get('retries', 0)}")
        lines.append(
            f"| {qid} | {cells[0]} | {cells[1]} | {cells[2]} | "
            f"{'да' if by[0].get(qid, {}).get('correct') else 'нет'} | "
            f"{'да' if by[1].get(qid, {}).get('correct') else 'нет'} | "
            f"{'да' if by[2].get(qid, {}).get('correct') else 'нет'} |"
        )

    lines += [
        "",
        "## Вывод",
        "",
        f"- Локальная 7b: {local7['correct']}/10 верных, schema {local7['schema_ok']}/{local7['generated']}, "
        f"{local7['retries']} ретраев, {local7['tok_per_sec']:.1f} tok/s.",
        f"- Локальная 14b: {local14['correct']}/10 верных, schema {local14['schema_ok']}/{local14['generated']}, "
        f"{local14['retries']} ретраев, {local14['tok_per_sec']:.1f} tok/s.",
        f"- Облако: {cloud['correct']}/10 верных, schema {cloud['schema_ok']}/{cloud['generated']}, "
        f"{cloud['retries']} ретраев, {cloud['tok_per_sec']:.1f} tok/s.",
        f"- Ловушки: 7b {local7['trap_exact']}/{local7['traps']} exact, "
        f"14b {local14['trap_exact']}/{local14['traps']}, cloud {cloud['trap_exact']}/{cloud['traps']}; "
        f"сочинённых — {local7['trap_invented']}, {local14['trap_invented']}, {cloud['trap_invented']}.",
        "",
        "Локальная модель приемлема там, где ответ явно лежит в 1–3 чанках и нужен "
        "короткий пересказ с цитатой: определение, число, простое правило. "
        "Она плохо держит составные вопросы, сравнение нескольких сущностей, "
        "AGM/гель и ответы, где нужно собрать факт из 4–5 чанков. "
        "Для таких вопросов нужна 14b или облако; 7b — только с обязательной проверкой.",
    ]

    path = os.path.join(RES, "cloud-report.md")
    open(path, "w", encoding="utf-8").write("\n".join(lines) + "\n")
    print("\n".join(lines))
    print(f"\nотчёт: {path}")


if __name__ == "__main__":
    main()
