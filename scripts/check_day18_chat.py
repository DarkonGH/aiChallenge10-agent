#!/usr/bin/env python3
"""Проверка дня 18 после перехода на MCP-сводку.

Модель должна сама собрать цепочку:
run_tool_schedule → mcp_forex_collect_forex (24 раза)
                  → mcp_forex_summary_summary_forex (раз в минуту).
Локального run_forex_schedule больше нет.
"""

import glob
import json
import re
import sys

ok = 0
total = 0


def check(condition, text):
    global ok, total
    total += 1
    if condition:
        ok += 1
        print(f"ok   {text}")
    else:
        print(f"FAIL {text}")


def load_ticks(path):
    out = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line:
                out.append(json.loads(line))
    return out


def load_turns(data_dir):
    paths = glob.glob(f"{data_dir}/*/session.jsonl")
    if not paths:
        return []
    turns = []
    current = None
    with open(paths[0], encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            message = (json.loads(line).get("message") or {})
            role = message.get("role")
            if role == "user":
                current = {"calls": [], "results": [], "text": ""}
                turns.append(current)
            elif role == "assistant" and current is not None:
                text = message.get("content") or ""
                if text:
                    current["text"] += text + "\n"
                for call in message.get("tool_calls") or []:
                    fn = call.get("function") or {}
                    raw = fn.get("arguments") or "{}"
                    try:
                        args = json.loads(raw)
                    except json.JSONDecodeError:
                        args = {}
                    current["calls"].append({"name": fn.get("name") or "", "args": args})
            elif role == "tool" and current is not None:
                current["results"].append({
                    "name": message.get("name") or "",
                    "content": message.get("content") or "",
                })
    return turns


def calls_named(turn, name):
    return [c for c in turn["calls"] if c["name"] == name]


def result_for(turn, name):
    for result in turn["results"]:
        if result["name"] == name:
            return result["content"]
    return ""


def parse_json(text):
    try:
        return json.loads(text)
    except (TypeError, json.JSONDecodeError):
        return None


def main():
    store_path, log_path, data_dir = sys.argv[1], sys.argv[2], sys.argv[3]
    ticks = load_ticks(store_path)
    log = open(log_path, encoding="utf-8").read()
    turns = load_turns(data_dir)

    check(len(ticks) == 24, f"в JSONL 24 записи (найдено {len(ticks)})")
    check(all(t.get("base") == "USD" and t.get("quote") == "RUB" for t in ticks),
          "все записи — USD/RUB")
    check(all(float(t.get("rate", 0)) > 0 for t in ticks),
          "у всех записей положительный курс")
    stamps = [t.get("fetched_at") for t in ticks]
    check(len(set(stamps)) == len(stamps), "все метки времени различаются")

    check(len(turns) == 1, f"в сессии один ход (найдено {len(turns)})")
    turn = turns[0] if turns else {"calls": [], "results": [], "text": ""}

    calls = turn["calls"]
    check(not any(c["name"] == "run_forex_schedule" for c in calls),
          "локальный run_forex_schedule не вызывался")
    schedules = calls_named(turn, "run_tool_schedule")
    check(len(schedules) == 1, f"модель вызвала run_tool_schedule один раз (найдено {len(schedules)})")

    if schedules:
        args = schedules[0]["args"]
        check(args.get("tool") == "mcp_forex_collect_forex",
              "основной инструмент — mcp_forex_collect_forex")
        check(args.get("interval_seconds") == 5, "интервал из запроса — 5 секунд")
        check(args.get("duration_seconds") == 120, "длительность из запроса — 120 секунд")
        check(args.get("summary_tool") == "mcp_forex_summary_summary_forex",
              "сводку делает MCP-инструмент summary_forex")
        check(args.get("summary_every_seconds") == 60,
              "сводка из запроса — раз в 60 секунд")
        summary_args = args.get("summary_args") or {}
        check(summary_args.get("pair") == "USD/RUB",
              "паре для сводки передан USD/RUB")

    check("[планировщик] инструмент mcp_forex_collect_forex, интервал 5s, длительность 2m0s" in log,
          "планировщик принял основной инструмент и интервал")
    check("[планировщик] сводка mcp_forex_summary_summary_forex каждые 1m0s" in log,
          "планировщик принял companion-сводку")

    runs = re.findall(r"\[запуск (\d+)\] mcp_forex_collect_forex →", log)
    check(len(runs) == 24, f"24 успешных запуска в логе (найдено {len(runs)})")
    check(runs and runs[0] == "1" and runs[-1] == "24",
          "запуски идут от 1 до 24")

    check("[сводка 1]" in log, "есть промежуточная сводка")
    check("[итоговая сводка]" in log, "есть итоговая сводка")
    check("[итог] mcp_forex_collect_forex: успешных запусков 24 из 24" in log,
          "итоговая строка: 24 успешных запуска")

    result = parse_json(result_for(turn, "run_tool_schedule")) or {}
    results = result.get("results") or []
    summaries = result.get("summaries") or []
    check(len(results) == 24, f"run_tool_schedule вернул 24 результата (найдено {len(results)})")
    check(len(summaries) >= 2, f"вернулось минимум две сводки (найдено {len(summaries)})")

    last = None
    if summaries:
        payload = parse_json(summaries[-1].get("output") or "")
        if payload:
            last = payload.get("report") or {}
    check(bool(last), "итоговая сводка содержит report")
    if last:
        check(last.get("count") == 24, f"сводка построена по 24 замерам (count={last.get('count')})")
        rates = [float(t["rate"]) for t in ticks]
        want = (min(rates), max(rates), sum(rates) / len(rates))
        got = (float(last.get("min", 0)), float(last.get("max", 0)), float(last.get("avg", 0)))
        check(all(abs(a - b) <= 0.0002 for a, b in zip(got, want)),
              "min/max/avg сводки совпадают с JSONL")

    text = turn["text"].lower()
    check("24" in text or "двадцат" in text,
          "финальный ответ упоминает число замеров")

    print(f"ИТОГ: {'ok' if ok == total else 'FAIL'} ({ok}/{total})")
    return 0 if ok == total else 1


if __name__ == "__main__":
    sys.exit(main())
