#!/usr/bin/env python3
"""Проверка дня 19: композиция трёх инструментов одного MCP-сервера.

Сценарии:
1. search → summarize → save_to_file, данные реально передаются.
2. search.empty=true → count=0, summarize/save не вызываются.
3. summarize.fail=true → ошибка, save_to_file не вызывается.
"""

import glob
import json
import os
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


def load_turns(data_dir):
    paths = glob.glob(os.path.join(data_dir, "*", "session.jsonl"))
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


def first_call(turn, name):
    for i, call in enumerate(turn["calls"]):
        if call["name"] == name:
            return i, call
    return -1, None


def result_for(turn, name):
    for result in turn["results"]:
        if result["name"] == name:
            return result["content"]
    return ""


def parse_json(text):
    """Достаёт JSON из ответа MCP, снимая обёртку untrusted-вывода."""
    if not text:
        return None
    marker = "<untrusted_tool_output"
    start = text.find(marker)
    if start >= 0:
        gt = text.find(">", start)
        if gt >= 0:
            payload = text[gt + 1:]
            end = payload.find("</untrusted_tool_output>")
            if end >= 0:
                payload = payload[:end]
            text = payload
    text = text.strip()
    if text.startswith("Данные внешнего инструмента"):
        nl = text.find("\n")
        if nl >= 0:
            text = text[nl + 1:].strip()
    try:
        return json.loads(text)
    except (TypeError, json.JSONDecodeError):
        return None


def main():
    reports, log_path, data_dir, work_dir = sys.argv[1:5]
    log = open(log_path, encoding="utf-8").read()
    turns = load_turns(data_dir)
    report = os.path.join(reports, "mcp-summary.md")

    check(os.path.exists(report), "mcp-summary.md создан")
    body = open(report, encoding="utf-8").read() if os.path.exists(report) else ""
    check(len(body) > 0, "mcp-summary.md не пустой")
    check("Резюме" in body, "в файле есть резюме")
    check("MCP" in body, "в файле есть тема MCP")
    files = sorted(os.listdir(reports)) if os.path.isdir(reports) else []
    check(files == ["mcp-summary.md"], f"в reports только mcp-summary.md (найдено {files})")

    check(len(turns) == 3, f"в сессии три сценария (найдено {len(turns)})")
    if len(turns) != 3:
        print(f"ИТОГ: FAIL ({ok}/{total})")
        return 1

    check("run_pipeline" not in log, "локального run_pipeline нет")
    check("mcp_forex" not in log.lower(), "forex в день 19 не используется")
    check("[сводка]" not in log.lower(), "текстовых LLM-сводок нет")

    # Сценарий 1: search → summarize → save_to_file.
    t1 = turns[0]
    search1 = calls_named(t1, "mcp_text_search")
    summarize1 = calls_named(t1, "mcp_text_summarize")
    save1 = calls_named(t1, "mcp_text_save_to_file")
    check(len(search1) >= 1, "сценарий 1: search вызван")
    check(len(summarize1) >= 1, "сценарий 1: summarize вызван")
    check(len(save1) == 1, "сценарий 1: save_to_file вызван один раз")

    si, _ = first_call(t1, "mcp_text_search")
    mi, _ = first_call(t1, "mcp_text_summarize")
    vi, _ = first_call(t1, "mcp_text_save_to_file")
    check(0 <= si < mi < vi, "сценарий 1: порядок search → summarize → save_to_file")

    search_result = parse_json(result_for(t1, "mcp_text_search")) or {}
    items = search_result.get("items") or []
    count = search_result.get("count")
    check(isinstance(count, int) and count >= 1, f"сценарий 1: search нашёл документы (count={count})")
    check(len(items) == count and count >= 1, "сценарий 1: items непустые и совпадают с count")

    if summarize1:
        passed = summarize1[0]["args"].get("items") or []
        check(isinstance(passed, list) and len(passed) > 0,
              "сценарий 1: в summarize передан непустой items")
        search_paths = {item.get("path") for item in items if isinstance(item, dict)}
        passed_paths = {item.get("path") for item in passed if isinstance(item, dict)}
        check(bool(passed_paths & search_paths),
              "сценарий 1: items в summarize взяты из search")

    summary_result = parse_json(result_for(t1, "mcp_text_summarize")) or {}
    summary_text = summary_result.get("summary") or ""
    check(bool(summary_text), "сценарий 1: summarize вернул непустое summary")

    if save1:
        args = save1[0]["args"]
        check(args.get("path") == "mcp-summary.md",
              "сценарий 1: save_to_file получил mcp-summary.md")
        check(bool(summary_text) and summary_text in (args.get("content") or ""),
              "сценарий 1: summary передан в content")
        saved = parse_json(result_for(t1, "mcp_text_save_to_file")) or {}
        check(saved.get("saved") is True, "сценарий 1: save_to_file вернул saved=true")

    # Сценарий 2: пустой search.
    t2 = turns[1]
    empty_search = calls_named(t2, "mcp_text_search")
    check(len(empty_search) == 1, "сценарий 2: search вызван один раз")
    if empty_search:
        check(empty_search[0]["args"].get("empty") is True,
              "сценарий 2: search.empty=true")
    empty_result = parse_json(result_for(t2, "mcp_text_search")) or {}
    check(empty_result.get("count") == 0 and empty_result.get("items") == [],
          "сценарий 2: search вернул count=0 и пустой items")
    check(not calls_named(t2, "mcp_text_summarize"),
          "сценарий 2: summarize не вызывался")
    check(not calls_named(t2, "mcp_text_save_to_file"),
          "сценарий 2: save_to_file не вызывался")
    low2 = t2["text"].lower()
    check("шаг 1" in low2 or "перв" in low2 or "пуст" in low2,
          "сценарий 2: модель объяснила остановку на первом шаге")

    # Сценарий 3: ошибка summarize.
    t3 = turns[2]
    check(bool(calls_named(t3, "mcp_text_search")), "сценарий 3: search вызван")
    fail_summaries = calls_named(t3, "mcp_text_summarize")
    check(len(fail_summaries) == 1, "сценарий 3: summarize вызван один раз")
    if fail_summaries:
        check(fail_summaries[0]["args"].get("fail") is True,
              "сценарий 3: summarize.fail=true")
    fail_text = result_for(t3, "mcp_text_summarize").lower()
    check("ошибка" in fail_text or "тестовый сбой" in fail_text,
          "сценарий 3: summarize вернул ошибку")
    check(not calls_named(t3, "mcp_text_save_to_file"),
          "сценарий 3: save_to_file не вызывался")
    low3 = t3["text"].lower()
    check("шаг 2" in low3 or "втор" in low3 or "summarize" in low3,
          "сценарий 3: модель объяснила остановку на втором шаге")

    check("mcp_text_search" in log and "mcp_text_summarize" in log
          and "mcp_text_save_to_file" in log,
          "в логе видны все три инструмента")
    check("run_pipeline" not in log, "в логе нет локального run_pipeline")

    print(f"ИТОГ: {'ok' if ok == total else 'FAIL'} ({ok}/{total})")
    return 0 if ok == total else 1


if __name__ == "__main__":
    sys.exit(main())
