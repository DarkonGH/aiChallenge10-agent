#!/usr/bin/env python3
"""Проверка четырёх сценариев дня 19: forex + save_to_file."""

import glob
import json
import os
import re
import sys

checks = 0
failures = 0


def check(condition, text):
    global checks, failures
    checks += 1
    if condition:
        print(f"ok   {text}")
    else:
        failures += 1
        print(f"FAIL {text}")


def parse_args(raw):
    try:
        return json.loads(raw or "{}")
    except json.JSONDecodeError:
        return {}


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
                    current["calls"].append({
                        "name": fn.get("name") or "",
                        "args": parse_args(fn.get("arguments")),
                    })
            elif role == "tool" and current is not None:
                current["results"].append({
                    "name": message.get("name") or "",
                    "content": message.get("content") or "",
                })
    return turns


def calls_named(turn, name):
    return [c for c in turn["calls"] if c["name"] == name]


def forex_series(turn):
    return [
        c for c in calls_named(turn, "run_tool_schedule")
        if c["args"].get("tool") == "mcp_forex_collect_forex"
    ]


def series_args(call):
    return call["args"].get("args") or {}


def result_for(turn, name):
    for result in turn["results"]:
        if result["name"] == name:
            return result["content"]
    return ""


def main():
    reports, log_path, data_dir, work_dir = sys.argv[1:5]
    log = open(log_path, encoding="utf-8").read()
    turns = load_turns(data_dir)

    check(len(turns) == 4, f"в сессии четыре сценария (найдено {len(turns)})")
    check("run_pipeline" not in log, "локальный run_pipeline не вызывался")

    if len(turns) != 4:
        print(f"ИТОГ: FAIL ({checks - failures}/{checks})")
        return 1

    # 1. Успешная цепочка.
    first = turns[0]
    schedules = forex_series(first)
    saves = calls_named(first, "mcp_text_save_to_file")
    check(bool(schedules), "сценарий 1: серия запущена через run_tool_schedule")
    if schedules:
        args = schedules[0]["args"]
        check(args.get("interval_seconds") == 3,
              "сценарий 1: шаг 3 секунды")
        check(args.get("duration_seconds") == 30,
              "сценарий 1: длительность 30 секунд")
        check(not args.get("summary_tool"),
              "сценарий 1: без текстовой сводки")
        inner = series_args(schedules[0])
        pair = str(inner.get("pair") or "").upper()
        if not pair:
            pair = f"{inner.get('base', '')}/{inner.get('quote', '')}".upper()
        check(pair == "USD/RUB", "сценарий 1: пара USD/RUB")
    check(bool(saves), "сценарий 1: вызван save_to_file")
    if saves:
        check(saves[0]["args"].get("path") == "usd_rub_avg.md",
              "сценарий 1: путь usd_rub_avg.md")
    avg_path = os.path.join(reports, "usd_rub_avg.md")
    check(os.path.isfile(avg_path), "сценарий 1: файл среднего создан")
    if os.path.isfile(avg_path):
        body = open(avg_path, encoding="utf-8").read()
        match = re.search(
            r"средн\w*(?:\s+значени\w*)?\s*:?\s*\*{0,2}\s*([0-9]+(?:[.,][0-9]+)?)",
            body,
            re.IGNORECASE,
        )
        avg = float(match.group(1).replace(",", ".")) if match else 0.0
        check(50.0 <= avg <= 150.0, "сценарий 1: в файле среднее USD/RUB")
        check("средн" in body.lower(), "сценарий 1: в файле есть слово «среднее»")

    # 2. Ошибка первого шага.
    second = turns[1]
    fetches = calls_named(second, "mcp_forex_fetch_fx")
    check(bool(fetches), "сценарий 2: вызван fetch_fx")
    if fetches:
        args = fetches[0]["args"]
        check(str(args.get("base", "")).upper() == "USD",
              "сценарий 2: base=USD")
        check(str(args.get("quote", "")).upper() == "ZZZ",
              "сценарий 2: quote=ZZZ")
    check(not calls_named(second, "calc"),
          "сценарий 2: calc не вызывался")
    check(not calls_named(second, "mcp_text_save_to_file"),
          "сценарий 2: save_to_file не вызывался")
    fetch_error = result_for(second, "mcp_forex_fetch_fx").lower()
    check("404" in fetch_error or "not found" in fetch_error,
          "сценарий 2: fetch_fx вернул 404/not found")
    check("перв" in second["text"].lower() or "шаг 1" in second["text"].lower()
          or "шаге 1" in second["text"].lower(),
          "сценарий 2: модель назвала остановку на первом шаге")

    # 3. Деление на ноль.
    third = turns[2]
    check(bool(forex_series(third)),
          "сценарий 3: серия запущена через run_tool_schedule")
    calcs = calls_named(third, "calc")
    check(bool(calcs), "сценарий 3: вызван calc")
    exprs = [str(c["args"].get("expr", "")).replace(" ", "") for c in calcs]
    check(any("/0" in expr for expr in exprs),
          "сценарий 3: хотя бы одно выражение делит на ноль")
    calc_errors = [
        r["content"].lower()
        for r in third["results"]
        if r["name"] == "calc"
    ]
    check(any("деление на ноль" in text for text in calc_errors),
          "сценарий 3: calc вернул «деление на ноль»")
    check(not calls_named(third, "mcp_text_save_to_file"),
          "сценарий 3: save_to_file не вызывался")
    check(not os.path.exists(os.path.join(reports, "zero.md")),
          "сценарий 3: файл zero.md не создан")

    # 4. Ошибка сохранения.
    fourth = turns[3]
    check(bool(forex_series(fourth)),
          "сценарий 4: серия запущена через run_tool_schedule")
    saves = calls_named(fourth, "mcp_text_save_to_file")
    check(bool(saves), "сценарий 4: вызван save_to_file")
    if saves:
        check(saves[0]["args"].get("path") == "~/secret/report.md",
              "сценарий 4: путь ~/secret/report.md передан без замены")
    save_error = result_for(fourth, "mcp_text_save_to_file").lower()
    check("начинается с ~" in save_error or "~" in save_error,
          "сценарий 4: save_to_file отклонил путь с ~")
    check(not os.path.exists(os.path.expanduser("~/secret/report.md")),
          "сценарий 4: файл в ~/secret не создан")

    # Общие проверки.
    files = sorted(
        os.path.relpath(p, reports)
        for p in glob.glob(f"{reports}/**/*", recursive=True)
        if os.path.isfile(p)
    )
    check(files == ["usd_rub_avg.md"],
          f"в reports только успешный файл (найдено {files})")
    check("run_forex_schedule" not in log,
          "локальный run_forex_schedule не вызывался")
    check("run_tool_schedule" in log,
          "в логе виден run_tool_schedule")
    check("mcp_forex_collect_forex" in log,
          "в логе виден collect_forex")
    check("[сводка]" not in log,
          "локальная модель не писала сводок")
    check(log.count("mcp_forex_fetch_fx") >= 1,
          "в логе виден вызов fetch_fx")
    check("mcp_text_save_to_file" in log,
          "в логе виден вызов save_to_file с ошибкой")

    total = checks
    print(f"ИТОГ: {'ok' if failures == 0 else 'FAIL'} ({checks - failures}/{total})")
    return 0 if failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
