# RAG: индексация документов

RAG — отдельный слой рядом с лексическим `text.search`. Он не заменяет
поиск по словам, а добавляет семантический индекс: документы режутся на
чанки, для чанков считаются эмбеддинги, индекс сохраняется в JSON.

## Пайплайн

```text
документы → извлечение текста → нормализация → чанки → эмбеддинги → JSON-индекс
запрос    → эмбеддинг → cosine → top-k → чанки с источниками
```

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

cmd/rag-index/  CLI для индексации
cmd/mcp-rag/    MCP-сервер rag_index/rag_search/rag_stats/rag_reload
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
| `rag_search` | ищет top-k чанков по смыслу |
| `rag_stats` | показывает документы, чанки, модель и путь индекса |
| `rag_reload` | перечитывает индекс с диска |

Пример конфигурации:

```json
{
  "name": "rag",
  "command": "./bin/mcp-rag",
  "lifecycle": "persistent",
  "required": false,
  "env": {"RAG_INDEX": "${RAG_INDEX}", "RAG_ROOT": "${RAG_ROOT}"},
  "schedule": ["rag_search"],
  "allow": ["rag_index", "rag_search", "rag_stats", "rag_reload"]
}
```

`rag_index` принимает пути внутри `RAG_ROOT`; выход за корень отклоняется.

## Ограничения

- PDF без текстового слоя не индексируется без OCR.
- JSON-индекс рассчитан на десятки-сотни страниц; для больших корпусов
  позже можно заменить `Store` на SQLite/FAISS.
- Эмбеддинги отправляют текст документа во внешний API; для закрытых
  документов используйте локальный Ollama.
- Гибридный поиск (`rag_search` + `text.search` через RRF) — следующий шаг.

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
