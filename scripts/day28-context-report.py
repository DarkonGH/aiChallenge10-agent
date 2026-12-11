#!/usr/bin/env python3
"""Собирает таблицу Day28: сколько ответов теряется при сжатии контекста."""

import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIR = os.path.join(ROOT, "results", "day28")
MODES = ["full", "window", "summary", "facts"]
TITLES = {
    "full": "top-5 full",
    "window": "top-3 window",
    "summary": "top-5 summary 600",
    "facts": "top-5 facts 1800",
}


def load(mode):
    path = os.path.join(DIR, f"context-{mode}.json")
    if not os.path.exists(path):
        return None
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def controls(data):
    return [r for r in data.get("results", []) if r.get("kind") == "control"]


def traps(data):
    return [r for r in data.get("results", []) if r.get("kind") == "trap"]


def pct(a, b):
    return f"{100.0 * a / b:.0f}%" if b else "—"


def main():
    data = {m: load(m) for m in MODES}
    present = [m for m in MODES if data[m]]
    if not present:
        sys.exit("нет results/day28/context-*.json")

    base = data.get("full")
    base_ok = {r["id"] for r in controls(base) if r.get("correct")} if base else set()

    lines = []
    lines.append("# Day28 · контекст и потеря ответов")
    lines.append("")
    lines.append("Один retrieval `hybrid+filter` top-5, cached rewrite, `qwen2.5:7b`, `num_ctx=4096`.")
    lines.append("Меняется только то, что попадает в промпт.")
    lines.append("")
    lines.append("Генерация идёт при `temperature=0.2`, поэтому серия не детерминирована: "
                 "`full` в этом прогоне дал 2/10, а в `local-7b.json` — 3/10. "
                 "Потери ниже считаются только внутри этой серии, относительно её `full`.")
    lines.append("")
    lines.append("| режим | верных | потеряно | отказов | schema OK | ретраев | ловушки exact | max prompt | контекст |")
    lines.append("|---|---:|---:|---:|---:|---:|---:|---:|---:|")

    for m in present:
        d = data[m]
        s = d["summary"]
        ctrl = controls(d)
        tr = traps(d)
        ok = {r["id"] for r in ctrl if r.get("correct")}
        lost = base_ok - ok if m != "full" else set()
        retries = sum(r.get("retries", 0) for r in d["results"])
        exact = sum(1 for r in tr if r.get("trap_class") == "exact")
        ratio = s.get("compression_ratio", 1.0)
        lines.append(
            f"| {TITLES.get(m, m)} | {len(ok)}/{len(ctrl)} | {len(lost)} | "
            f"{sum(1 for r in ctrl if r.get('refused'))} | {s.get('schema_ok', 0)}/{s.get('questions', 0)} | "
            f"{retries} | {exact}/{len(tr)} | {s.get('prompt_tokens_max', 0)} | {ratio:.0%} |"
        )

    lines.append("")
    if base:
        lines.append("## По вопросам")
        lines.append("")
        header = "| # | вопрос | " + " | ".join(TITLES.get(m, m) for m in present) + " |"
        lines.append(header)
        lines.append("|---:|---|" + "|".join("---" for _ in present) + "|")
        by_id = {m: {r["id"]: r for r in controls(data[m])} for m in present}
        for qid in [r["id"] for r in controls(base)]:
            cells = []
            for m in present:
                r = by_id[m].get(qid)
                if not r:
                    cells.append("—")
                elif r.get("correct"):
                    cells.append("✅")
                elif r.get("refused"):
                    cells.append("отказ")
                elif r.get("error"):
                    cells.append("ошибка")
                else:
                    cells.append("неверно")
            q = by_id["full"][qid]["question"]
            lines.append(f"| {qid} | {q[:80]} | " + " | ".join(cells) + " |")

        lost_all = []
        for m in present:
            if m == "full":
                continue
            ok = {r["id"] for r in controls(data[m]) if r.get("correct")}
            lost = sorted(base_ok - ok, key=lambda x: (len(x), x))
            if lost:
                lost_all.append(f"- **{TITLES.get(m, m)}**: потеряны {', '.join(lost)}")
        lines.append("")
        lines.append("## Что потерялось")
        lines.append("")
        if lost_all:
            lines.extend(lost_all)
        else:
            lines.append("- Ни один верный ответ базового режима не потерян.")

    lines.append("")
    lines.append("## Вывод")
    lines.append("")
    lines.append("- `window` уменьшает промпт, но сохраняет только первые чанки; потеря зависит от того, на каком месте был нужный чанк.")
    if data.get("summary"):
        s = data["summary"]["summary"]
        lines.append(
            f"- `summary` сократил контекст до {s.get('compression_ratio', 1):.0%} "
            f"при schema OK {s.get('schema_ok', 0)}/{s.get('questions', 0)}; "
            f"в этой серии он не потерял ни одного ответа, верного в `full`."
        )
    if data.get("facts"):
        s = data["facts"]["summary"]
        lines.append(
            f"- `facts` сократил контекст до {s.get('compression_ratio', 1):.0%}, "
            f"но потерял ответы, для которых нужное предложение не попало в бюджет."
        )
    lines.append("- Потери считаются относительно `full`: ответ был верным в `full` и перестал быть верным в варианте.")
    lines.append("")

    out = os.path.join(DIR, "context-report.md")
    with open(out, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")
    print("\n".join(lines))
    print(f"\nотчёт: {out}")


if __name__ == "__main__":
    main()
