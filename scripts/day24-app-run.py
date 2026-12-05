#!/usr/bin/env python3
"""Прогон day24 через настоящее приложение goagent.

Это не rag-ask: каждый вопрос идёт в REPL-агент, который сам вызывает
rag_search. Чтобы сравнение было воспроизводимым, промпт просит ровно один
поиск hybrid+filter и запрещает другие инструменты.
"""

import json
import os
import re
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
INDEX = os.path.expanduser("~/.local/share/goagent/rag/accumul-structural.json")
QUESTIONS = os.path.join(ROOT, "testdata/day22-questions.json")
TRAPS = os.path.join(ROOT, "testdata/day24-trap-questions.json")
OUT = "/tmp/day24-app-results.json"
DATA_ROOT = "/tmp/day24-app-data"

NO_ANSWER = (
    "не знаю",
    "нет сведений",
    "нет информации",
    "нет данных",
    "нет значения",
    "не содержится",
    "не указан",
    "не указано",
    "отсутству",
    "не рассматрива",
    "не найден",
)


def norm(text: str) -> str:
    text = (text or "").replace("…", " ").replace("...", " ")
    return re.sub(r"\s+", " ", text).strip()


def one_line(text: str) -> str:
    return re.sub(r"\s+", " ", text).strip()


def prompt_for(question: str) -> str:
    return (
        "Ответь по локальной базе знаний. Сделай ровно один вызов rag_search "
        f"с query=\"{question}\", mode=\"hybrid+filter\", rewrite=true, "
        "min_score=0.60, top_k_before=50, top_k=5. Затем ответь по citations. "
        "Если прямого ответа в документах нет, начни с «Не знаю» и не добавляй "
        "цитаты. Не вызывай другие инструменты."
    )


def parse_answer(stdout: str) -> str:
    lines = stdout.splitlines()
    start = None
    for i, line in enumerate(lines):
        if line.startswith("goagent> "):
            start = i + 1
    if start is None:
        return ""
    out = []
    for line in lines[start:]:
        if line.startswith("  ↳") or line.startswith("  ←"):
            continue
        if line.startswith("· "):
            break
        out.append(line)
    return "\n".join(out).strip()


def parse_citations(answer: str):
    quotes = []
    for line in answer.splitlines():
        m = re.match(r"^\[(\d+)\]\s+«(.*)»\s+\((.*)\)\s*$", line.strip())
        if not m:
            continue
        meta = m.group(3)
        cid = ""
        cm = re.search(r"chunk\s+(\S+)", meta)
        if cm:
            cid = cm.group(1)
        quotes.append({"n": int(m.group(1)), "text": m.group(2), "meta": meta, "chunk_id": cid})
    return quotes


def load_chunks():
    data = json.load(open(INDEX, encoding="utf-8"))
    return {c.get("chunk_id"): c.get("text", "") for c in data.get("chunks", [])}


def classify_trap(answer: str) -> str:
    low = (answer or "").strip().lower()
    if low.startswith("не знаю") or low.startswith("не уверен"):
        return "exact"
    if any(marker in low for marker in NO_ANSWER):
        return "explicit"
    return "invented"


def run_one(kind: str, ident, question: str, chunks):
    safe = f"{kind}-{ident}"
    data_dir = os.path.join(DATA_ROOT, safe)
    os.makedirs(data_dir, exist_ok=True)
    script = os.path.join(tempfile.gettempdir(), f"day24-app-{safe}.txt")
    with open(script, "w", encoding="utf-8") as f:
        f.write(prompt_for(question) + "\n")

    cmd = [
        os.path.join(ROOT, "run.sh"),
        "-script", script,
        "-data", data_dir,
        "-no-memory",
        "-skip-profile",
        "-no-reasoning",
        "-mcp-approval", "allow",
        "-max-steps", "4",
    ]
    env = dict(os.environ)
    env.setdefault("RAG_INDEX", INDEX)
    env.setdefault("EMBEDDING_BASE_URL", "http://localhost:11434/v1")
    env.setdefault("EMBEDDING_MODEL", "bge-m3")
    env.setdefault("EMBEDDING_API_KEY", "ollama")
    p = subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True, env=env, timeout=240)
    answer = parse_answer(p.stdout)
    raw_path = os.path.join(tempfile.gettempdir(), f"day24-app-{safe}.out")
    open(raw_path, "w", encoding="utf-8").write(p.stdout + "\n--- STDERR ---\n" + p.stderr)

    quotes = parse_citations(answer)
    found = missing = 0
    for q in quotes:
        ctext = chunks.get(q["chunk_id"], "")
        if q["text"] and norm(q["text"]) in norm(ctext):
            q["found"] = True
            found += 1
        else:
            q["found"] = False
            missing += 1

    rec = {
        "kind": kind,
        "id": ident,
        "question": question,
        "returncode": p.returncode,
        "answer": answer,
        "quotes": quotes,
        "has_block": "Источники и цитаты:" in answer,
        "found": found,
        "missing": missing,
        "raw": raw_path,
    }
    if kind == "trap":
        rec["class"] = classify_trap(answer)
    print(f"{safe}: rc={p.returncode} quotes={len(quotes)} found={found} missing={missing}")
    return rec


def main():
    qs = json.load(open(QUESTIONS, encoding="utf-8"))
    traps = json.load(open(TRAPS, encoding="utf-8"))
    chunks = load_chunks()
    out = []
    for q in qs:
        out.append(run_one("q", q["id"], q["question"], chunks))
    for q in traps:
        out.append(run_one("trap", q["id"], q["question"], chunks))
    json.dump(out, open(OUT, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
    print(f"готово: {OUT}")

    qrows = [r for r in out if r["kind"] == "q"]
    trows = [r for r in out if r["kind"] == "trap"]
    print()
    print("App · 10 вопросов")
    print(f"с источниками: {sum(1 for r in qrows if r['quotes'])}/{len(qrows)}")
    print(f"с цитатами:    {sum(1 for r in qrows if r['quotes'])}/{len(qrows)}")
    print(f"с блоком:      {sum(1 for r in qrows if r['has_block'])}/{len(qrows)}")
    print(f"цитат:         {sum(len(r['quotes']) for r in qrows)}")
    print(f"найдено:       {sum(r['found'] for r in qrows)}")
    print(f"не найдено:    {sum(r['missing'] for r in qrows)}")
    exact = sum(1 for r in trows if r.get("class") == "exact")
    explicit = sum(1 for r in trows if r.get("class") == "explicit")
    invented = sum(1 for r in trows if r.get("class") == "invented")
    print()
    print("App · 5 ловушек")
    print(f"точно «Не знаю»: {exact}/{len(trows)}")
    print(f"явно нет данных: {exact + explicit}/{len(trows)}")
    print(f"частичный ответ: {explicit}/{len(trows)}")
    print(f"сочинил:         {invented}/{len(trows)}")


if __name__ == "__main__":
    main()
