# RAG: индексация документов

RAG — отдельный слой рядом с лексическим `text.search`. Он не заменяет
поиск по словам, а добавляет семантический индекс: документы режутся на
чанки, для чанков считаются эмбеддинги, индекс сохраняется в JSON.

## Пайплайн

```text
документы → извлечение текста → нормализация → чанки → эмбеддинги → JSON-индекс
запрос    → эмбеддинг → cosine → top-k → чанки с источниками
```

Поиск может работать в четырёх режимах: `vector`, `filter`, `lexical`,
`hybrid`. Фильтр отсекает нерелевантные чанки по порогу, лексический поиск
добавляет BM25, hybrid объединяет vector и BM25 через RRF.

Чанкинг, извлечение и эмбеддинги делает Go-код, а не модель. Модель только
запускает индексацию или поиск через MCP-инструменты.

## Пакеты

```text
internal/rag/
  types.go      Document, Chunk, Index, Hit, Page
  extract.go    md/txt/go/pdf → текст
  chunk.go      чанки с overlap
  embed.go      Embedder, hash и OpenAI-совместимый embedder
  store.go      атомарное сохранение JSON
  index.go      сборка индекса
  search.go     cosine и top-k
  filter.go     порог similarity и top-k после фильтра
  lexical.go    BM25 по тексту чанков
  fusion.go     RRF-объединение vector + lexical
  hybrid.go     hybrid-поиск
  rewrite.go    переформулировка вопроса через LLM

cmd/rag-index/        CLI для индексации
cmd/rag-ask/          CLI: поиск + ответ LLM, режимы и rewrite
cmd/rag-bench/        сравнение vector/filter/hybrid на 10 вопросах
cmd/rag-lex-bench/    сравнение vector/lexical/hybrid на точных токенах
cmd/rag-rewrite/      генерация кэша переформулировок
cmd/rag-rewrite-bench сравнение исходного и переформулированного запроса
cmd/mcp-rag/          MCP-сервер rag_*
```

## Индексация

```bash
go run ./cmd/rag-index \
  -root README.md -root MCP.md -root AGENT.md -root TASK.md \
  -out /tmp/rag-index.json \
  -chunk-size 1000 -overlap 150
```

Для PDF нужен `pdftotext` из poppler:

```bash
pdftotext -layout document.pdf -
```

Если текста в PDF нет (скан), индексация завершается понятной ошибкой:
нужен OCR.

Для офлайн-проверки без сети:

```bash
EMBEDDING_PROVIDER=hash go run ./cmd/rag-index -root README.md -out /tmp/rag-index.json
```

`hash`-эмбеддер детерминированный, но не семантический; он годится для
тестов, а не для демонстрации качества поиска.

## Эмбеддинги

Основной провайдер — OpenAI-совместимый `/v1/embeddings`:

```bash
EMBEDDING_BASE_URL=https://api.openai.com/v1
EMBEDDING_API_KEY=...
EMBEDDING_MODEL=text-embedding-3-small
```

Локальный вариант — Ollama с OpenAI-совместимым API:

```bash
EMBEDDING_BASE_URL=http://localhost:11434/v1
EMBEDDING_MODEL=nomic-embed-text
```

## JSON-индекс

```json
{
  "version": 1,
  "created_at": "2026-12-01T15:14:52Z",
  "embedder": {"id": "hash:64", "dim": 64},
  "chunking": {"size": 1000, "overlap": 150},
  "documents": [
    {"path": "README.md", "sha256": "...", "pages": 1, "chunks": 42}
  ],
  "chunks": [
    {
      "id": "abc123:0007",
      "doc": "README.md",
      "page": 1,
      "heading": "RAG",
      "ordinal": 7,
      "text": "...",
      "vector": [0.1, -0.2]
    }
  ]
}
```

Индекс хранится вне рабочего каталога, по умолчанию:

```text
~/.local/share/goagent/rag/index.json
```

Путь переопределяется `RAG_INDEX`. `version`, `embedder.id` и `dim`
позволяют понять, что индекс построен другой моделью и его нужно
пересобрать.

## MCP-сервер

`cmd/mcp-rag` — локальный MCP-сервер с постоянным соединением
(`lifecycle: "persistent"` в `mcp.json`): он держит индекс и кэш в памяти,
поэтому поиск не перечитывает JSON на каждый вызов.

Инструменты:

| Инструмент | Что делает |
|---|---|
| `rag_index` | индексирует файлы/каталоги и сохраняет JSON |
| `rag_search` | ищет top-k чанков; режимы `vector`, `filter`, `lexical`, `hybrid`, `hybrid+filter`; `rewrite=true` переписывает вопрос |
| `rag_config` | показывает/меняет `mode`, `min_score`, `top_k_before`, `top_k_after` |
| `rag_stats` | показывает документы, чанки, модель и путь индекса |
| `rag_reload` | перечитывает индекс с диска |
| `rag_use` | переключает активный индекс |
| `rag_list` | показывает доступные индексы |

Пример конфигурации:

```json
{
  "name": "rag",
  "command": "./bin/mcp-rag",
  "lifecycle": "persistent",
  "required": false,
  "env": {"RAG_INDEX": "${RAG_INDEX}", "RAG_ROOT": "${RAG_ROOT}"},
  "schedule": ["rag_search"],
  "allow": [
    "rag_index", "rag_search", "rag_stats", "rag_reload",
    "rag_use", "rag_list", "rag_config"
  ]
}
```

`rag_index` принимает пути внутри `RAG_ROOT`; выход за корень отклоняется.

## Фильтр релевантности

Второй этап после векторного поиска — порог cosine-близости. Фильтр не
переставляет чанки, а только отбрасывает те, что ниже порога:

```text
запрос → cosine top-50 → отсечение score < min_score → top-5 → LLM
```

Значения по умолчанию:

```text
min_score    = 0.63
top_k_before = 50
top_k_after  = 5
```

Порог калибровался на 10 контрольных вопросах. `hit@5` — нужный чанк
остался, `loose@5` — попали в нужный раздел, `junk@5` — суммарный мусор
в top-5 по 10 вопросам.

| индекс | режим | hit@5 | loose@5 | junk@5 |
|---|---|---:|---:|---:|
| structural | vector | 7/10 | 9/10 | 14 |
| structural | filter 0.62 | 7/10 | 9/10 | 11 |
| structural | filter 0.63 | 7/10 | 9/10 | 11 |
| structural | filter 0.64 | 7/10 | 8/10 | 11 |
| fixed | vector | 7/10 | 7/10 | 15 |
| fixed | filter 0.62 | 7/10 | 7/10 | 12 |
| fixed | filter 0.63 | 7/10 | 7/10 | 11 |
| fixed | filter 0.64 | 7/10 | 6/10 | 9 |

`0.63` — максимум, который убирает мусор, не теряя `hit`/`loose`.
На `0.64` начинают пропадать нужные разделы. `top_k_before` проверялся
на 10, 20, 30 и 50: top-5 и метрики одинаковые, поэтому 50 — максимальный
запас кандидатов без потери качества.

Примеры:

```bash
go run ./cmd/rag-ask \
  -index "$HOME/.local/share/goagent/rag/accumul-structural.json" \
  -question "Чем гелевый аккумулятор отличается от обычного?" \
  -mode filter -min-score 0.63 -top-k-before 50 -top-k-after 5
```

В MCP:

```json
{"query":"...","mode":"filter","min_score":0.63,"top_k_before":50,"top_k_after":5}
```

Настроить значения по умолчанию для сервера:

```json
{"mode":"filter","min_score":0.63,"top_k_before":50,"top_k_after":5}
```

`rag_config` с `reset=true` возвращает значения по умолчанию. Порог
отсекает только нерелевантные чанки; если нужного факта нет в top-50,
фильтр его не добавит — для этого нужен rewrite или другой запрос.

## Лексический поиск и hybrid

Векторный поиск хорошо находит смысл, но может промахнуться на точном
токене: имени функции, коде ошибки, версии зависимости. Рядом с ним
работает BM25 по тем же чанкам, а результаты объединяются через RRF.

### BM25

```text
score(D, Q) = Σ idf(q) * tf(q,D) * (k1 + 1) /
              (tf(q,D) + k1 * (1 - b + b * |D| / avgdl))
```

```text
k1 = 1.2
b  = 0.75
idf = ln(1 + (N - df + 0.5) / (df + 0.5))
```

Токенизатор:

- lower-case и `ё → е`;
- Unicode-буквы и цифры;
- `_` внутри идентификатора сохраняется: `rag_search`, `RAG_INDEX`;
- точка между цифрами сохраняется: `1.25.0`, `v1.32.0`;
- остальная пунктуация делит токены.

Для каждого чанка индексируется не только `text`, но и `file`, `section`,
`heading` — это помогает вопросам «где определена функция».

### RRF

Результаты vector top-50 и BM25 top-50 объединяются по рангам:

```text
score(d) = Σ 1 / (k + rank_i(d))
k = 60
```

RRF не требует нормализации cosine и BM25 к одной шкале. Чанк, найденный
обоими поисками, получает сумму вкладов и поднимается выше. По умолчанию
веса равные; `FuseWeighted` позволяет менять вклад vector/lexical.

### Режимы `rag_search`

| `mode` | Что делает | `min_score` |
|---|---|---|
| `vector` | cosine top-k | не используется |
| `filter` | cosine top-50 → отсечение по порогу → top-5 | используется |
| `lexical` | только BM25 | не используется |
| `hybrid` | vector top-50 + BM25 top-50 → RRF → top-5 | не используется |
| `hybrid+filter` | vector top-50 → порог cosine → + BM25 top-50 → RRF → top-5 | используется |

`hybrid` не смешивается с порогом cosine: RRF-скор имеет другую шкалу.
В `hybrid+filter` порог применяется только к векторной ветке, а BM25
остаётся без порога. Так точные совпадения не пропадают из-за низкого
cosine, а слабые векторные кандидаты отсекаются до RRF.

### Сжатие контекста в `rag_search`

`context_mode` применяется после поиска и до подстановки чанков в промпт:

| `context_mode` | Что оставляет |
|---|---|
| `full` | все найденные чанки без изменений |
| `window` | первые N чанков (`context_window`, по умолчанию 3) |
| `summary` | лучший непрерывный фрагмент каждого чанка (`max_chunk_chars`, по умолчанию 600) |
| `facts` | по одному релевантному вопросу предложению на чанк (`max_total_chars`, по умолчанию 2500) |

Сжатие не пересказывает текст: выбранные предложения остаются дословными,
поэтому цитаты продолжают проверяться как подстроки. `window` уменьшает
число чанков, `summary`/`facts` — длину каждого чанка. Чем агрессивнее
режим, тем меньше промпт и тем выше риск, что модель потеряет нужный факт
или сошлётся на маркер, которого нет в сжатом контексте.

### Индекс кода

Для точных токенов нужен индекс по исходникам, а не по PDF:

```bash
go run ./cmd/rag-index \
  -root internal/rag -root cmd/mcp-rag -root cmd/rag-ask -root cmd/rag-bench \
  -root RAG.md -root MCP.md -root go.mod \
  -strategy fixed -chunk-size 900 -overlap 120 \
  -out ~/.local/share/goagent/rag/code-hybrid.json
```

`go.mod` индексируется как обычный текст: `.mod` добавлен в поддерживаемые
расширения.

### Результат на точных вопросах

10 вопросов: `rag_stats`, `vector_score`, `lexical_score`, `rag_reload`,
`rag_config`, `rag_list`, `logDateRE`, `sameSection`, `v1.8.0`,
точный текст ошибки про overlap.

| режим | hit@5 | MRR |
|---|---:|---:|
| vector | 6/10 | 0.312 |
| lexical | 9/10 | 0.708 |
| hybrid | **10/10** | **0.950** |

Вектор промахивается на `vector_score`, `lexical_score`, `logDateRE`,
`sameSection`; hybrid находит все 10, потому что добавляет точное
совпадение токена.

### Регрессия на PDF-вопросах

Те же 10 вопросов дня 22, `top_k_before=50`, `top_k_after=5`:

| индекс | режим | hit@5 | loose@5 | junk@5 |
|---|---|---:|---:|---:|
| structural | vector | 7/10 | 9/10 | 14 |
| structural | hybrid | 7/10 | 7/10 | 13 |
| structural | filter 0.63 | 7/10 | 9/10 | 11 |
| fixed | vector | 7/10 | 7/10 | 15 |
| fixed | hybrid | 7/10 | 7/10 | 12 |
| fixed | filter 0.63 | 7/10 | 7/10 | 11 |

Hybrid исправляет Q1 на обоих индексах: в top-5 попадает чанк со списком
трёх типов. Но на structural он теряет Q6 и Q8: лексические совпадения
вытесняют семантические чанки. Поэтому hybrid — не замена фильтру, а
другой инструмент; итоговый режим нужно выбирать по типу вопроса.

Примеры:

```bash
go run ./cmd/rag-ask \
  -index "$HOME/.local/share/goagent/rag/code-hybrid.json" \
  -question "Что показывает rag_stats?" \
  -mode hybrid -top-k-before 50 -top-k-after 5
```

```json
{"query":"Что показывает rag_stats?","mode":"hybrid","top_k_before":50,"top_k_after":5}
```

Проверка на точных токенах:

```bash
go run ./cmd/rag-lex-bench -details
```

Регрессия на PDF:

```bash
go run ./cmd/rag-bench -details
```

## Переформулировка запроса

Перед поиском вопрос можно переписать в поисковый запрос. Это отдельный
этап: исходный вопрос остаётся для ответа, а в индекс уходит `search_query`.

```text
вопрос → rewrite → поиск (vector/lexical/hybrid) → top-5 → LLM
```

Переписывает модель. Правила промпта:

- вернуть только поисковый запрос, без ответа и пояснений;
- сохранить точные идентификаторы: имена функций, инструментов, полей,
  переменных окружения, коды ошибок и версии;
- добавить ключевые термины и синонимы, которые могут встретиться в тексте;
- писать на языке вопроса.

Если модель потеряла идентификатор вроде `rag_list`, `RAG_INDEX` или
`v1.8.0`, Go-код добавляет его обратно: rewrite не должен менять точные
токены.

### CLI и MCP

```bash
go run ./cmd/rag-ask \
  -index "$HOME/.local/share/goagent/rag/accumul-structural.json" \
  -question "Какие три разновидности свинцово-кислотных аккумуляторов описаны в документе?" \
  -mode hybrid -rewrite -top-k-before 50 -top-k-after 5
```

В JSON появятся `search_query` и `rewrite`:

```json
{
  "question": "Какие три разновидности ...",
  "search_query": "три разновидности свинцово-кислотных аккумуляторов ...",
  "rewrite": {"original": "...", "query": "..."}
}
```

В MCP:

```json
{"query":"...","mode":"hybrid","rewrite":true,"top_k_before":50,"top_k_after":5}
```

`rag_search` вернёт `query` (фактический запрос), `original_query` и
`rewrite`; по ним видно, что ушло в поиск.

### Кэш для воспроизводимых прогонов

Модель недетерминирована, поэтому для сравнения используется кэш:

```bash
go run ./cmd/rag-rewrite \
  -questions testdata/day22-questions.json \
  -out testdata/day23-rewrites.json
```

Повторный запуск без `-force` берёт готовые переформулировки и не тратит
LLM-вызовы. Для одного вопроса можно поправить запись в JSON вручную и
перезапустить бенч.

### Результат: исходный vs переформулированный

10 вопросов дня 22, `top_k_before=50`, `top_k_after=5`, `min_score=0.63`.

| индекс | режим | запрос | hit@5 | loose@5 | junk@5 | MRR |
|---|---|---|---:|---:|---:|---:|
| structural | vector | исходный | 7/10 | 9/10 | 14 | 0.525 |
| structural | vector | rewrite | 7/10 | 7/10 | 12 | 0.490 |
| structural | hybrid | исходный | 7/10 | 7/10 | 13 | 0.517 |
| structural | hybrid | rewrite | **9/10** | 8/10 | 11 | **0.600** |
| structural | filter | исходный | 7/10 | 9/10 | 11 | 0.525 |
| structural | filter | rewrite | 5/10 | 7/10 | 8 | 0.420 |
| fixed | vector | исходный | 7/10 | 7/10 | 15 | 0.520 |
| fixed | vector | rewrite | 6/10 | 5/10 | 15 | 0.475 |
| fixed | hybrid | исходный | 7/10 | 7/10 | 12 | 0.517 |
| fixed | hybrid | rewrite | **9/10** | 6/10 | 11 | **0.592** |
| fixed | filter | исходный | 7/10 | 7/10 | 11 | 0.520 |
| fixed | filter | rewrite | 4/10 | 4/10 | 10 | 0.400 |

Главный вывод: rewrite хорошо работает вместе с hybrid.

- hybrid: `hit@5` 7/10 → **9/10** на обоих индексах;
- hybrid: `junk@5` 13 → 11 (structural) и 12 → 11 (fixed);
- hybrid: MRR 0.517 → 0.600 / 0.592;
- исправлены Q1, Q3 и Q8;
- Q10 не исправлен: нужного чанка нет даже в top-50.

С vector и filter rewrite ведёт себя хуже:

- vector: structural hit не изменился, loose 9 → 7; fixed hit 7 → 6;
- filter: hit 7 → 5 (structural) и 7 → 4 (fixed), потому что
  переформулированный запрос даёт другие cosine-оценки, и порог `0.63`
  отсекает часть нужных чанков.

Поэтому rewrite — не универсальное улучшение, а этап, который надо
сочетать с hybrid и заново калибровать порог, если после него стоит filter.

Проверка:

```bash
go run ./cmd/rag-rewrite-bench -details
```

## Итоговое сравнение на 10 вопросах

10 контрольных вопросов дня 22, `top_k_before=50`, `top_k_after=5`.
`hit@5` — нужный чанк попал в контекст, `loose@5` — попали в нужный
раздел, `junk@5` — суммарный мусор в top-5 по 10 вопросам, `MRR` —
позиция первого правильного чанка.

| индекс | вариант | hit@5 | loose@5 | junk@5 | MRR |
|---|---|---:|---:|---:|---:|
| structural | vector | 7/10 | 9/10 | 14 | 0.525 |
| structural | vector+filter | 7/10 | 9/10 | 11 | 0.525 |
| structural | hybrid | 7/10 | 7/10 | 13 | 0.517 |
| structural | hybrid+rewrite | 9/10 | 8/10 | 11 | 0.600 |
| structural | **hybrid+rewrite+filter @0.60** | **9/10** | **8/10** | **12** | **0.617** |
| fixed | vector | 7/10 | 7/10 | 15 | 0.520 |
| fixed | vector+filter | 7/10 | 7/10 | 11 | 0.520 |
| fixed | hybrid | 7/10 | 7/10 | 12 | 0.517 |
| fixed | hybrid+rewrite | 9/10 | 6/10 | 11 | 0.592 |
| fixed | **hybrid+rewrite+filter @0.60** | **9/10** | **6/10** | **12** | **0.608** |

Что видно:

- **vector + filter** не меняет `hit`, но убирает мусор: 14 → 11
  (structural) и 15 → 11 (fixed). Фильтр не добавляет чанки, которых не
  было в top-50.
- **hybrid** без rewrite всё ещё 7/10: лексика помогает точным токенам,
  но не общим формулировкам.
- **hybrid + rewrite** — главный скачок: 7/10 → **9/10** на обоих
  индексах, junk 13/12 → 11, MRR 0.517 → 0.600/0.592. Исправлены Q1, Q3
  и Q8.
- **hybrid + rewrite + filter** при `0.60` сохраняет 9/10, поднимает MRR
  до 0.617/0.608, но добавляет один мусорный чанк: 11 → 12. Это не
  бесплатный выигрыш, а компромисс «лучше позиция первого правильного
  чанка, чуть больше шума».
- при `0.63` фильтр после rewrite слишком агрессивен: `hit@5` падает до
  7/10. Порог `0.63` калибровался для исходных вопросов, а не для
  переформулированных.
- `0.45–0.55` фактически не меняют top-5 относительно hybrid+rewrite.
- Q10 не исправляется ни одним вариантом: нужного чанка нет в top-50.
  Это ограничение индекса/чанкинга, а не фильтра.

### Какой chunking выиграл

**structural**. При итоговом `hybrid+rewrite+filter @0.60`:

```text
structural: hit 9/10, loose 8/10, junk 12, MRR 0.617
fixed:      hit 9/10, loose 6/10, junk 12, MRR 0.608
```

`hit` и `junk` равны, но structural лучше по `loose` (8 против 6) и MRR.
Причина — структурные чанки сохраняют границы разделов, поэтому
`loose@5` чаще попадает в правильный раздел; fixed-чанки чаще режут
контекст на середине.

### Итоговая команда

```bash
go run ./cmd/rag-ask \
  -index "$HOME/.local/share/goagent/rag/accumul-structural.json" \
  -question "..." \
  -mode hybrid+filter -rewrite \
  -min-score 0.60 -top-k-before 50 -top-k-after 5
```

Полный прогон:

```bash
go run ./cmd/rag-final-bench -details
```

## Источники и цитаты

`rag_search` возвращает не только `hits`, но и готовые `quotes` и
`citations`. Цитаты строятся детерминированно из найденных чанков
(`rag.BuildQuotes`), а не берутся из ответа модели, поэтому модель не может
потерять или исказить ссылку.

Формат `citations` — одна строка на чанк, источник в скобках сразу после
цитаты:

```text
Источники и цитаты:
[1] «Существует как минимум три разновидности...» (pdf · 2. Разновидности аккумуляторов · стр. 2 · chunk 8d5f5c65468c645d:0005)
[2] «Третий тип АКБ ... имеет смешанную или гибридную конструкцию...» (pdf · 2. Разновидности аккумуляторов · стр. 2 · chunk 8d5f5c65468c645d:0006)
```

В тексте ответа модель ставит номера `[1]`, `[2]` после фактических
утверждений — как сноски в книге. Блок `Источники и цитаты` внизу расшифровывает
эти номера. Отдельный список источников модель не пишет.

Каждая цитата обрезается до **120 символов** и приводится к одной строке.
Метаданные источника идут в скобках после цитаты. `app.ensureCitations`
автоматически добавляет этот блок из последнего `rag_search` текущего хода —
просить модель «вставь ссылки и цитаты» не нужно. Если модель делала несколько
поисков, номера `[n]` в финальном ответе должны относиться к последнему вызову:
`rag_search` возвращает `citation_hint`, а системный промпт запрещает смешивать
нумерацию разных выдач.

## Ограничения

- PDF без текстового слоя не индексируется без OCR.
- JSON-индекс рассчитан на десятки-сотни страниц; для больших корпусов
  позже можно заменить `Store` на SQLite/FAISS.
- Эмбеддинги отправляют текст документа во внешний API; для закрытых
  документов используйте локальный Ollama.
- BM25 не делает стемминг: «стратегии» и «стратегия» — разные токены.
  Для русского это иногда мешает; векторный поиск в таких случаях
  компенсирует лексику.
- Hybrid с равными весами может вытеснять семантические чанки точными
  совпадениями. Веса `FuseWeighted` пока не калибровались на большом
  наборе; текущий вариант — осознанно простой baseline.
- Rewrite добавляет LLM-вызов и недетерминирован: для сравнений нужен
  кэш `testdata/day23-rewrites.json`, иначе два прогона дадут разные
  запросы. На 10 вопросах rewrite улучшает hybrid, но ухудшает vector и
  filter. Порог после rewrite калибруется заново: `0.63` режет hit до
  7/10, `0.60` сохраняет 9/10.
- Rewrite не гарантирует ответ: Q3 после rewrite находит чанк с
  сульфатацией, но LLM всё равно может не назвать её в ответе. Это
  generation-ошибка, а не retrieval.

## Стратегии chunking

`rag-index` и `mcp-rag` поддерживают две стратегии. Выбор хранится в индексе
как `chunking.strategy` и возвращается в `rag_stats`.

### `structural` (по умолчанию)

Режет по структуре документа:

- Markdown — по заголовкам `#…######`, секция хранится как
  `H1 → H2 → H3`; заголовки внутри fenced code игнорируются;
- логи — секция по первой дате `20xx-xx-xx` в чанке, иначе по уровню
  `ERROR/WARN/INFO/DEBUG/TRACE`, иначе по имени файла;
- PDF — страница режется на сегменты по найденным заголовкам
  (шрифт/жирность/позиция), каждый сегмент получает свою секцию,
  текущая секция переносится на следующие страницы;
- остальные тексты — по абзацам с ограничением размера.

### `fixed`

Режет только по размеру и перекрытию, без разбора заголовков. Метаданные
`source/title/file` сохраняются, но `section` для Markdown не строится
иерархически.

```bash
go run ./cmd/rag-index -root ./docs -out /tmp/rag.json \
  -chunk-size 1000 -overlap 150 -strategy fixed
```

В MCP:

```json
{"paths":["docs"],"chunk_size":1000,"overlap":150,"strategy":"fixed"}
```

## Несколько индексов

CLI уже умеет писать индекс в любой файл:

```bash
go run ./cmd/rag-index -root ./docs -out /tmp/rag-docs.json
go run ./cmd/rag-index -root ./src  -out /tmp/rag-code.json
```

`mcp-rag` хранит именованные индексы рядом с `RAG_INDEX`:

- `rag_index({..., "index":"docs"})` — собрать `<каталог RAG_INDEX>/docs.json` и сделать его активным;
- `rag_use({"index":"code"})` — переключиться на `code.json`;
- `rag_list({})` — показать доступные индексы, их чанки, стратегию и активный;
- `rag_search({"query":"...", "index":"docs"})` — разовый поиск по конкретному индексу без переключения;
- `rag_stats({})`, `rag_reload({})` — работают с активным индексом.

Имя индекса — только basename без каталогов; `.json` добавляется автоматически. Стартовый активный индекс задаёт `RAG_INDEX`.

## Локальная генерация и строгая схема (Day28)

`cmd/rag-ask` умеет отвечать не только через облачный OpenAI-совместимый
endpoint, но и через native Ollama API:

```bash
./bin/rag-ask -provider ollama -structured \
  -model qwen2.5:7b \
  -index "$HOME/.local/share/goagent/rag/accumul-structural.json" \
  -mode hybrid+filter -top-k 5 -top-k-before 50 -min-score 0.60 \
  -num-ctx 4096 -num-predict 768 -temperature 0 -seed 42 \
  -question "Чем опасен глубокий переразряд?"
```

В режиме `-structured` модель обязана вернуть JSON:

```json
{
  "refused": false,
  "answer": "Переразряд вызывает сульфатацию пластин [1].",
  "citations": [
    {
      "marker": 1,
      "chunk_id": "8d5f5c65468c645d:0005",
      "quote": "глубокий переразряд вызывает сульфатацию пластин"
    }
  ]
}
```

Валидатор проверяет:

- `refused=true` → `citations=[]`, в ответе нет `[n]`, текст начинается с «Не знаю»;
- `refused=false` → есть хотя бы одна цитата, а маркеры `[n]` и записи
  `citations` совпадают в обе стороны;
- `chunk_id` есть среди переданных чанков;
- `quote` — дословная подстрока чанка после нормализации кавычек, тире и
  пробелов, длиной 8–600 символов;
- цитата не пересказывает текст и не склеивает разные предложения.

При ошибке модели отправляется repair-сообщение с точной причиной. По
умолчанию допускается 2 ретрая. Если ответ так и не стал валидным,
возвращается канонический отказ, а не частичный JSON. Для
воспроизводимости eval запускается с `temperature=0` и `seed=42`;
`num_predict=768` оставляет место для citations, а при
`done_reason=length` следующий ретрай получает 1024 токена.

Матрица на 10 control + 5 traps:

```bash
./scripts/day28-format.sh
python3 scripts/day28-format-report.py
```

Отчёт: `results/day28/format-report.md`. Он считает ретраи отдельно по
10 control-вопросам: schema OK, ответы с первого раза, вопросы с ретраями,
общее число ретраев и максимум на вопрос.

### Сравнение с облаком

Тот же retrieval, схема и валидатор можно прогнать через облачный
OpenAI-совместимый endpoint:

```bash
./scripts/day28-cloud.sh
python3 scripts/day28-cloud-report.py
```

Скрипт берёт `LLM_BASE_URL`, `OPENAI_API_KEY`, `LLM_MODEL` и
`LLM_EXTRA_HEADERS` из `~/.env`. Для reasoning-модели лимит ответа
поднят до 8192 токенов, иначе рассуждения съедают весь бюджет. Отчёт:
`results/day28/cloud-report.md`; сводная таблица — в
`results/day28/local-report.md`, раздел 7.
