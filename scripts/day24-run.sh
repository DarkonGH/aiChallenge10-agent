#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

INDEX="${INDEX:-$HOME/.local/share/goagent/rag/accumul-structural.json}"
OUT="${OUT:-/tmp/day24-validation.json}"
QUESTIONS="${QUESTIONS:-testdata/day22-questions.json}"

export EMBEDDING_BASE_URL="${EMBEDDING_BASE_URL:-http://localhost:11434/v1}"
export EMBEDDING_MODEL="${EMBEDDING_MODEL:-bge-m3}"
export EMBEDDING_API_KEY="${EMBEDDING_API_KEY:-ollama}"

go build -o bin/rag-ask ./cmd/rag-ask

python3 - "$INDEX" "$QUESTIONS" "$OUT" <<'PY'
import json, os, subprocess, sys
index, questions_path, out_path = sys.argv[1:4]
root = os.getcwd()
qs = json.load(open(questions_path, encoding="utf-8"))
out = []
for q in qs:
    cmd = [
        os.path.join(root, "bin/rag-ask"),
        "-index", index,
        "-question", q["question"],
        "-mode", "hybrid+filter",
        "-rewrite",
        "-min-score", "0.60",
        "-top-k-before", "50",
        "-top-k", "5",
    ]
    p = None
    for attempt in range(3):
        p = subprocess.run(cmd, cwd=root, capture_output=True, text=True, env=os.environ)
        if p.returncode == 0:
            break
        print(f"Q{q.get('id')}: retry {attempt + 1}/3", file=sys.stderr)
    rec = {
        "id": q.get("id"), "question": q["question"],
        "expected": q.get("expected"), "section": q.get("section"),
        "returncode": p.returncode,
    }
    if p.returncode == 0:
        rec["result"] = json.loads(p.stdout)
    else:
        rec["error"] = p.stderr[-1000:]
    out.append(rec)
    print(f"Q{rec['id']}: rc={p.returncode}")
json.dump(out, open(out_path, "w", encoding="utf-8"), ensure_ascii=False, indent=2)
print(f"готово: {out_path}")
PY

python3 scripts/day24-report.py "$OUT" | tee /tmp/day24-report.log
