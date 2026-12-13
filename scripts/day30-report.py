#!/usr/bin/env python3
"""Day30: markdown tables from the hybrid JSON reports."""

import json
import os

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
RES = os.path.join(ROOT, "results", "day30")


def load(name):
    path = os.path.join(RES, name)
    if not os.path.exists(path):
        return None
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def flag(v):
    return "ok" if v else "fail"


def checks(r):
    c = r["checks"]
    parts = [flag(c.get("format")), flag(c.get("contract"))]
    if c.get("consistency") is not None:
        parts.append(f"{flag(c['consistency'])} {c.get('consistency_score', 0):.2f}")
    else:
        parts.append("—")
    if judge_ran(c):
        parts.append(f"{flag(c['judge'])} {c.get('judge_score', 0):.2f}")
    else:
        parts.append("—")
    return " / ".join(parts)


def table(doc):
    print("| # | id | kind | локально | проверки fmt/contract/cons/judge | маршрут | причина | верно | облако | $ |")
    print("|---|---|---|---:|---|---|---|---:|---:|---:|")
    for i, r in enumerate(doc["results"], 1):
        cloud = r.get("cloud") or {}
        print(
            f"| {i} | {r['id']} | {r['kind']} | {r['local']['elapsed_ms']/1000:.1f} с | "
            f"{checks(r)} | {r['route']} | {r.get('reason','')} | "
            f"{'да' if r['correct'] else 'нет'} | {cloud.get('elapsed_ms',0)/1000:.1f} с | "
            f"{r.get('cost_usd',0):.6f} |"
        )


def judge_ran(c):
    return bool(c.get("judge_ran") or c.get("judge_score", 0) > 0 or c.get("judge_reasons"))


def judge_matrix(doc):
    tp = fp = fn = tn = 0
    for r in doc["results"]:
        c = r["checks"]
        if not judge_ran(c):
            continue
        passed = c.get("judge", False)
        correct = r.get("local_correct", False)
        if passed and correct:
            tp += 1
        elif passed and not correct:
            fp += 1
        elif not passed and correct:
            fn += 1
        else:
            tn += 1
    print(f"| судья pass | {tp} | {fp} |")
    print(f"| судья fail | {fn} | {tn} |")


def summary_line(label, doc):
    s = doc["summary"]
    kept = 0
    if s["request_bytes"]:
        kept = s["local_request_bytes_kept"] * 100 / s["request_bytes"]
    print(
        f"| {label} | {s['local'] + s['local_degraded']} | {s['cloud']} | "
        f"{s['correct_total']}/{s['total']} | {s['cloud_cost_usd']:.6f} | "
        f"{s['local_bytes_kept']/1024:.1f} | {kept:.0f}% | {s['duration_ms']/1000:.1f} |"
    )


def main():
    online = load("online.json")
    offline = load("offline.json")
    allcloud = load("all-cloud.json")
    if not online:
        raise SystemExit("нет results/day30/online.json")
    print("## Сводка\n")
    print("| режим | локально | облако | верных | $ | данные локально, КБ | доля | время, с |")
    print("|---|---:|---:|---:|---:|---:|---:|---:|")
    summary_line("online", online)
    if offline:
        summary_line("offline", offline)
    if allcloud:
        summary_line("all-cloud", allcloud)
    print("\n## Запросы online\n")
    table(online)
    print("\n## Судья\n")
    print("| | локально верно | локально неверно |")
    print("|---|---:|---:|")
    judge_matrix(online)
    if offline:
        print("\n## Запросы offline\n")
        table(offline)
    if allcloud:
        print("\n## Запросы all-cloud\n")
        table(allcloud)


if __name__ == "__main__":
    main()
