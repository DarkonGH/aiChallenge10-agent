#!/usr/bin/env python3
"""Проверка ответов day24: источники, цитаты, смысл и дословность.

На вход — JSON, собранный прогоном bin/rag-ask по 10 вопросам:
    [{"id":1,"question":"...","result":{"answer":"...","sources":[...],"quotes":[...]}}]

Печатает отчёт и итоговые счётчики. Для каждой цитаты ищет её текст в
исходном чанке с тем же chunk_id. Хвостовое многоточие и разница в пробелах
не считаются расхождением: цитата в отчёте — это фрагмент, а не весь чанк.
"""

import json
import re
import sys

PATH = sys.argv[1] if len(sys.argv) > 1 else "/tmp/day24-validation.json"


def norm(text: str) -> str:
    text = (text or "").replace("…", " ").replace("...", " ")
    return re.sub(r"\s+", " ", text).strip()


def quote_found(quote: dict, sources: list[dict]) -> tuple[bool, str]:
    qtext = norm(quote.get("text", ""))
    if not qtext:
        return False, "пустая цитата"
    cid = quote.get("chunk_id", "")
    candidates = [s for s in sources if s.get("chunk_id") == cid] if cid else sources
    if not candidates:
        candidates = sources
    for src in candidates:
        if qtext in norm(src.get("text", "")):
            return True, ""
    return False, qtext[:90]


def body(answer: str) -> str:
    return re.split(r"\n\s*Источники и цитаты:\s*\n", answer or "", maxsplit=1)[0]


def words(text: str) -> set[str]:
    return {w for w in re.findall(r"[a-zа-яё0-9_]{4,}", (text or "").lower())}


def overlap(answer: str, quotes: list[dict]) -> float:
    base = words(body(answer))
    if not base:
        return 0.0
    scores = []
    for q in quotes:
        qw = words(q.get("text", ""))
        if qw:
            scores.append(len(base & qw) / len(qw))
    return min(scores) if scores else 0.0


def main() -> None:
    data = json.load(open(PATH, encoding="utf-8"))
    total_src = total_quotes = found = missing = 0
    all_have_sources = all_have_quotes = all_have_block = True
    min_overlap = 1.0
    rows = []

    print("Day24 · цитаты и источники")
    print("10 контрольных вопросов · hybrid+filter · rewrite · top-5")
    print()
    print(f"{'#':>2}  {'src':>3} {'quot':>4} {'found':>5} {'miss':>4} {'lex':>7}")
    for row in data:
        res = row.get("result") or {}
        answer = res.get("answer", "")
        sources = res.get("sources") or []
        quotes = res.get("quotes") or []
        ok_src = len(sources) > 0
        ok_quote = len(quotes) > 0
        ok_block = "Источники и цитаты:" in answer
        all_have_sources &= ok_src
        all_have_quotes &= ok_quote
        all_have_block &= ok_block
        total_src += len(sources)
        total_quotes += len(quotes)

        q_found = 0
        q_missing = 0
        bad = []
        for q in quotes:
            ok, snippet = quote_found(q, sources)
            if ok:
                found += 1
                q_found += 1
            else:
                missing += 1
                q_missing += 1
                bad.append(snippet)
        used = {int(n) for n in re.findall(r"\[(\d+)\]", body(answer))}
        selected = [q for i, q in enumerate(quotes, 1) if not used or i in used]
        ov = overlap(answer, selected)
        min_overlap = min(min_overlap, ov)
        rows.append((row.get("id"), ok_src, ok_quote, ok_block, q_found, q_missing, ov))
        print(f"{str(row.get('id')):>2}  {len(sources):>3} {len(quotes):>4} {q_found:>5} {q_missing:>4} {ov:>7.3f}")
        if bad:
            print("    не найдено: " + " | ".join(bad))

    print()
    print(f"ответов с источниками: {sum(1 for r in rows if r[1])}/{len(rows)}")
    print(f"ответов с цитатами:    {sum(1 for r in rows if r[2])}/{len(rows)}")
    print(f"ответов с блоком:      {sum(1 for r in rows if r[3])}/{len(rows)}")
    print(f"цитат всего:           {total_quotes}")
    print(f"цитат найдено дословно:{found}")
    print(f"цитат не найдено:      {missing}")
    if total_quotes:
        print(f"доля не найденных:     {missing / total_quotes:.1%}")
    print(f"минимальный лексический overlap: {min_overlap:.3f}")
    print()
    print("Смысл: overlap — только доля слов цитаты, встречающихся в теле ответа;")
    print("это не оценка смысла и не проверка поддержки. Смысл проверяется")
    print("вручную/LLM-судьёй. Дословность: цитата после")
    print("нормализации пробелов и хвостового «…» является подстрокой своего чанка.")


if __name__ == "__main__":
    main()
