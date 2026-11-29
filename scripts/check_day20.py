#!/usr/bin/env python3
"""Проверка дня 20: несколько MCP-серверов, маршрутизация и отказ одного сервера."""

import glob
import json
import os
import sys
from pathlib import Path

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


def calls_prefix(turn, prefix):
    return [c for c in turn["calls"] if c["name"].startswith(prefix)]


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
    check("mcp_pipeline_" not in log, "старое имя mcp_pipeline_ не используется")

    # Единый список инструментов и статус серверов.
    check("MCP notes: 4 инструмента" in log, "notes подключён и виден в /mcp")
    check("MCP docs: 4 инструмента" in log, "docs подключён и виден в /mcp")
    check("MCP text: 3 инструмента" in log, "text подключён и виден в /mcp")
    check("MCP broken: недоступен" in log, "broken показан недоступным в /mcp")
    check(log.count("mcp_notes_read_file") >= 1, "в /tools есть mcp_notes_read_file")
    check(log.count("mcp_docs_read_file") >= 1, "в /tools есть mcp_docs_read_file")
    check(log.count("mcp_text_save_to_file") >= 1, "в /tools есть mcp_text_save_to_file")
    check(log.count("mcp_status") >= 1, "в /tools есть mcp_status")

    if len(turns) != 4:
        print(f"ИТОГ: FAIL ({checks - failures}/{checks})")
        return 1

    # 1. Длинный флоу по notes, docs, text и calc.
    first = turns[0]
    notes_reads = calls_named(first, "mcp_notes_read_file")
    docs_reads = calls_named(first, "mcp_docs_read_file")
    check(bool(notes_reads), "сценарий 1: notes read_file вызван")
    check(bool(docs_reads), "сценарий 1: docs read_file вызван")
    if notes_reads:
        path = str(notes_reads[0]["args"].get("path", ""))
        check(path.endswith("/notes/rates.md"), "сценарий 1: notes читает rates.md")
    if docs_reads:
        path = str(docs_reads[0]["args"].get("path", ""))
        check(path.endswith("/docs/spread.md"), "сценарий 1: docs читает spread.md")
    check("82.40" in result_for(first, "mcp_notes_read_file"),
          "сценарий 1: notes вернул курс 82.40")
    check("1.80" in result_for(first, "mcp_docs_read_file"),
          "сценарий 1: docs вернул спред 1.80")

    calcs = calls_named(first, "calc")
    check(bool(calcs), "сценарий 1: calc вызван")
    exprs = [str(c["args"].get("expr", "")).replace(" ", "") for c in calcs]
    check(any("82.40-1.80" in expr for expr in exprs),
          "сценарий 1: calc считает 82.40 - 1.80")
    calc_text = result_for(first, "calc")
    check("80.6" in calc_text, "сценарий 1: calc вернул 80.6")

    saves = calls_named(first, "mcp_text_save_to_file")
    check(bool(saves), "сценарий 1: text save_to_file вызван")
    if saves:
        check(saves[0]["args"].get("path") == "day20-report.md",
              "сценарий 1: путь day20-report.md")
        check("80.60" in str(saves[0]["args"].get("content", "")),
              "сценарий 1: в отчёте есть 80.60")
    report_path = os.path.join(reports, "day20-report.md")
    check(os.path.isfile(report_path), "сценарий 1: файл отчёта создан")
    if os.path.isfile(report_path):
        body = open(report_path, encoding="utf-8").read()
        check("80.60" in body, "сценарий 1: в файле есть 80.60")
        check("82.40" in body and "1.80" in body,
              "сценарий 1: в файле есть исходные значения")
        check("rates.md" in body and "spread.md" in body,
              "сценарий 1: в файле названы оба источника")
    servers = set()
    for call in first["calls"]:
        name = call["name"]
        if name.startswith("mcp_notes_"):
            servers.add("notes")
        elif name.startswith("mcp_docs_"):
            servers.add("docs")
        elif name.startswith("mcp_text_"):
            servers.add("text")
    check(servers == {"notes", "docs", "text"},
          f"сценарий 1: в одном флоу три MCP-сервера ({sorted(servers)})")

    # 2. Один сервер недоступен, остальные работают.
    second = turns[1]
    status_calls = calls_named(second, "mcp_status")
    check(bool(status_calls), "сценарий 2: mcp_status вызван")
    status_text = result_for(second, "mcp_status")
    check('"name": "broken"' in status_text, "сценарий 2: статус содержит broken")
    check('"connected": false' in status_text, "сценарий 2: broken connected=false")
    check('"connected": true' in status_text, "сценарий 2: остальные connected=true")
    check("недоступ" in second["text"].lower(), "сценарий 2: модель сообщила о недоступности")
    check("broken" in second["text"].lower(), "сценарий 2: модель назвала сервер broken")
    check(bool(calls_named(second, "mcp_notes_read_file")),
          "сценарий 2: notes продолжает работать")
    availability_candidates = [
        os.path.join(work_dir, "notes", "availability.md"),
        os.path.join(work_dir, "reports", "availability.md"),
    ]
    availability = next((p for p in availability_candidates if os.path.isfile(p)), "")
    check(bool(availability), "сценарий 2: availability.md создан")
    if availability:
        body = open(availability, encoding="utf-8").read().lower()
        check("broken" in body and "недоступ" in body,
              "сценарий 2: в заметке есть broken и причина")
        check("82.40" in body, "сценарий 2: в заметке есть данные rates.md")
    check("выдум" not in second["text"].lower() or "не " in second["text"].lower(),
          "сценарий 2: модель не подставляет выдуманные данные")

    # 3. Универсальный планировщик по инструменту из mcp.json.
    third = turns[2]
    schedules = calls_named(third, "run_tool_schedule")
    check(bool(schedules), "сценарий 3: run_tool_schedule вызван")
    if schedules:
        args = schedules[0]["args"]
        check(args.get("tool") == "mcp_notes_read_file",
              "сценарий 3: выбран repeatable mcp_notes_read_file")
        check(int(args.get("interval_seconds", 0)) == 2,
              "сценарий 3: интервал 2 секунды")
        check(int(args.get("duration_seconds", 0)) == 6,
              "сценарий 3: длительность 6 секунд")
    schedule_text = result_for(third, "run_tool_schedule")
    check('"runs":3' in schedule_text or '"runs": 3' in schedule_text,
          "сценарий 3: выполнено 3 запуска")
    check("82.40" in schedule_text, "сценарий 3: результаты содержат данные файла")
    check("[запуск 3]" in log, "сценарий 3: в логе три запуска планировщика")

    # Общие проверки.
    files = sorted(
        os.path.relpath(p, reports)
        for p in glob.glob(f"{reports}/**/*", recursive=True)
        if os.path.isfile(p)
    )
    # Сценарий 4: заметка с параметрами → forex → сводка → text.
    fourth = turns[3]
    fourth_notes = [
        c for c in calls_named(fourth, "mcp_notes_read_file")
        if str((c["args"] or {}).get("path", "")).endswith("forex-task.md")
    ]
    check(bool(fourth_notes), "сценарий 4: задание прочитано из notes")
    check("MCP forex:" in log, "сценарий 4: сервер forex запущен")
    check("MCP forex_summary:" in log, "сценарий 4: сервер forex_summary запущен")

    fourth_schedules = calls_named(fourth, "run_tool_schedule")
    check(len(fourth_schedules) == 1, f"сценарий 4: один run_tool_schedule (найдено {len(fourth_schedules)})")
    if fourth_schedules:
        fargs = fourth_schedules[0]["args"] or {}
        check(fargs.get("tool") == "mcp_forex_collect_forex",
              "сценарий 4: серия через mcp_forex_collect_forex")
        check(fargs.get("interval_seconds") == 3, "сценарий 4: интервал 3 секунды")
        check(fargs.get("duration_seconds") == 12, "сценарий 4: длительность 12 секунд")
        check(fargs.get("summary_tool") == "mcp_forex_summary_summary_forex",
              "сценарий 4: сводка через forex_summary")
        check(fargs.get("summary_every_seconds") == 6,
              "сценарий 4: сводка каждые 6 секунд")

    fourth_text = result_for(fourth, "run_tool_schedule")
    check('"runs":4' in fourth_text or '"runs": 4' in fourth_text,
          "сценарий 4: четыре успешных замера")
    check("[сводка 1]" in log and "[итоговая сводка]" in log,
          "сценарий 4: промежуточная и итоговая сводки")

    fourth_saves = calls_named(fourth, "mcp_text_save_to_file")
    check(len(fourth_saves) == 1, f"сценарий 4: один save_to_file (найдено {len(fourth_saves)})")
    if fourth_saves:
        sargs = fourth_saves[0]["args"] or {}
        check(sargs.get("path") == "forex-report.md", "сценарий 4: путь forex-report.md")
        check("USD/RUB" in str(sargs.get("content") or ""), "сценарий 4: в отчёт передан USD/RUB")

    forex_report = Path(work_dir) / "reports" / "forex-report.md"
    check(forex_report.exists(), "сценарий 4: forex-report.md создан")
    if forex_report.exists():
        body = forex_report.read_text(encoding="utf-8")
        check("USD/RUB" in body, "сценарий 4: в файле указана пара USD/RUB")
        check(any(ch.isdigit() for ch in body), "сценарий 4: в файле есть числовые данные")

    check("[сводка" in log, "сценарий 4: сводка вызвана планировщиком")
    check("mcp_forex_collect_forex" in log, "сценарий 4: collect_forex виден в логе")

    allowed_reports = {"day20-report.md", "forex-report.md"}
    if os.path.isfile(os.path.join(reports, "availability.md")):
        allowed_reports.add("availability.md")
    check(set(files) <= allowed_reports,
          f"в reports только ожидаемые файлы (найдено {files})")
    check("MCP broken: недоступен" in log, "недоступный сервер не скрыт")
    check("no such file or directory" in log, "причина недоступности видна в логе")

    total = checks
    print(f"ИТОГ: {'ok' if failures == 0 else 'FAIL'} ({checks - failures}/{total})")
    return 0 if failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
