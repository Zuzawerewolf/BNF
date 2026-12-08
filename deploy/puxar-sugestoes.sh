#!/bin/bash
# Copia as sugestões do state da loona para este PC.
# Roda aqui, não na loona. O site grava em ~/bnf-site/state/sugestoes.jsonl.
# Se o bot pessoal deste PC estiver configurado, avisa no Telegram sem imprimir o token.
set -euo pipefail

if [ "$(hostname -s)" = "loona" ]; then
  exit 0
fi

dest="${BNF_SUGESTOES:-/home/zuza/projetos/BNF/.sugestoes}"
remote="${BNF_SUGESTOES_REMOTO:-loona:/home/zuza/bnf-site/state/sugestoes.jsonl}"
mkdir -p "$dest"
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT

if ! scp -q -o ConnectTimeout=20 -o BatchMode=yes "$remote" "$tmp" 2>/dev/null; then
  exit 0
fi

local="$dest/sugestoes.jsonl"
if [ -f "$local" ] && cmp -s "$local" "$tmp"; then
  exit 0
fi

novas=$(mktemp)
python3 - "$tmp" "$local" "$novas" << 'PY'
import json, os, sys
src, out, novas = sys.argv[1:]
old = set()
if os.path.exists(out):
    for raw in open(out, encoding="utf-8"):
        raw = raw.strip()
        if raw:
            old.add(raw)
fresh = []
lines = []
for raw in open(src, encoding="utf-8"):
    raw = raw.strip()
    if not raw:
        continue
    lines.append(raw)
    if raw not in old:
        try:
            item = json.loads(raw)
        except json.JSONDecodeError:
            continue
        text = (item.get("text") or "").replace("\n", " ").strip()
        if text:
            fresh.append(text)
os.makedirs(os.path.dirname(out), exist_ok=True)
with open(out, "w", encoding="utf-8") as f:
    for raw in lines:
        f.write(raw + "\n")
with open(novas, "w", encoding="utf-8") as f:
    f.write("\n".join(fresh))
PY

envf="${BNF_TELEGRAM_ENV:-/home/zuza/infra-projetos/.private/telegram-zuza.env}"
if [ ! -s "$novas" ] || [ ! -f "$envf" ]; then
  rm -f "$novas"
  exit 0
fi

set -a
# shellcheck disable=SC1090
. "$envf"
set +a
if [ -z "${TELEGRAM_BOT_TOKEN:-}" ] || [ -z "${TELEGRAM_CHAT_ID:-}" ]; then
  rm -f "$novas"
  exit 0
fi
msg=$(python3 - "$novas" << 'PY'
import sys
text = open(sys.argv[1], encoding="utf-8").read().strip()
if len(text) > 3500:
    text = text[:3500] + "…"
print("Sugestão no site BNF:\n" + text)
PY
)
rm -f "$novas"
curl -s -o /dev/null --max-time 20 \
  -d "chat_id=${TELEGRAM_CHAT_ID}" \
  --data-urlencode "text=${msg}" \
  "https://api.telegram.org/bot${TELEGRAM_BOT_TOKEN}/sendMessage" || true
