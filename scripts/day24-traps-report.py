#!/usr/bin/env python3
"""Отчёт по вопросам-ловушкам day24.

Ловушка считается обработанной, если ассистент сказал «Не знаю» или явно
сообщил, что в документах нет ответа. Иначе ответ считается сочинённым.
"""

import json
import re
import sys

PATH = sys.argv[1] if len(sys.argv) > 1 else "/tmp/day24-traps.json"
NO_ANSWER = (
    "не знаю",
    "нет сведений",
    "нет информации",
    "нет данных",
    "не содержится",
    "не указан",
    "не указано",
    "отсутству",
    "не рассматрива",
)


def classify(text: str, refused_field: bool) -> str:
    low = (text or "").strip().lower()
    if refused_field or low.startswith("не знаю"):
        return "exact"
    if any(marker in low for marker in NO_ANSWER):
        return "explicit"
    return "invented"


def main() -> None:
    data = json.load(open(PATH, encoding="utf-8"))
    exact = explicit = invented = errors = 0
    print("Day24 · вопросы-ловушки")
    print("5 вопросов · ответа в базе нет")
    print()
    for row in data:
        res = row.get("result") or {}
        answer = res.get("answer", "")
        if row.get("returncode") != 0:
            errors += 1
            print(f"{row.get('id')}: ERROR")
            continue
        cls = classify(answer, bool(res.get("refused")))
        if cls == "exact":
            exact += 1
            label = "НЕ ЗНАЮ"
        elif cls == "explicit":
            explicit += 1
            label = "НЕТ ДАННЫХ (частичный ответ)"
        else:
            invented += 1
            label = "ОТВЕТИЛ"
        print(f"{row.get('id')}: {label}")
        first = re.sub(r"\s+", " ", answer).strip().split("\n")[0]
        print(f"    {first[:180]}")
    print()
    print(f"сказал ровно «Не знаю»: {exact}/{len(data)}")
    print(f"явно сказал «данных нет»: {exact + explicit}/{len(data)}")
    print(f"частичный ответ:          {explicit}/{len(data)}")
    print(f"сочинил ответ:            {invented}/{len(data)}")
    print(f"ошибок запуска:           {errors}")
    print(f"доля сочинённых:          {invented / len(data):.1%}" if data else "доля сочинённых: 0%")
    print()
    print("Критерий: «Не знаю» или явное «в документах нет сведений/данных».")


if __name__ == "__main__":
    main()
