#!/bin/bash
# Atualiza o site sem derrubar: sobe a versão nova na mesma porta (SO_REUSEPORT),
# espera o /healthz e só então desliga a antiga. Se a nova não ficar saudável, a antiga continua.
#
# Uso: deploy.sh          # só faz algo se a main mudou
#      deploy.sh --force  # reconstrói mesmo sem mudança
set -euo pipefail

# O checkout abaixo pode trocar este arquivo enquanto o bash ainda o lê.
if [ -z "${BNF_DEPLOY_COPY:-}" ]; then
  copy=$(mktemp)
  cp "$0" "$copy"
  BNF_DEPLOY_COPY="$copy" exec bash "$copy" "$@"
fi
trap 'rm -f "$BNF_DEPLOY_COPY"' EXIT

: "${BNF_HOME:=/home/zuza/bnf-site}"
: "${BNF_HOST:=loona}"
: "${BNF_LISTEN:=100.105.195.180:3080}"
: "${BNF_BRANCH:=main}"
SRC="$BNF_HOME/src"
STATE="$BNF_HOME/state"
ENV_FILE="$BNF_HOME/bnf.env"

host=$(hostname -s)
if [ "${host,,}" != "${BNF_HOST,,}" ]; then
  echo "deploy.sh: este script só roda na $BNF_HOST" >&2
  exit 1
fi
exec 9>"$BNF_HOME/deploy.lock"
flock -n 9 || { echo "outro deploy em andamento"; exit 0; }

git -C "$SRC" fetch -q origin "$BNF_BRANCH"
remote=$(git -C "$SRC" rev-parse "origin/$BNF_BRANCH")
running=$(docker ps --filter label=bnf.site=1 --format '{{.Label "bnf.rev"}}' | head -1)
if [ "${1:-}" != "--force" ] && [ "$remote" = "$running" ]; then
  exit 0
fi
git -C "$SRC" checkout -q --detach "$remote"
tag="bnf-site:${remote:0:12}"
echo "construindo $tag"
docker build -q -t "$tag" "$SRC" >/dev/null

old=$(docker ps -a --filter label=bnf.site=1 --format '{{.Names}}')
new=bnf-a
if echo "$old" | grep -qx bnf-a; then new=bnf-b; fi
docker rm -f "$new" >/dev/null 2>&1 || true

mkdir -p "$STATE"
docker run -d --name "$new" \
  --label bnf.site=1 --label "bnf.rev=$remote" \
  --network host --user 1000:1000 \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --memory 256m --pids-limit 256 \
  --log-opt max-size=10m --log-opt max-file=3 \
  --restart unless-stopped \
  --env-file "$ENV_FILE" -e "LISTEN=$BNF_LISTEN" -e DATA_DIR=/data \
  -v "$STATE:/data" \
  "$tag" >/dev/null

for _ in $(seq 1 60); do
  status=$(docker inspect -f '{{.State.Health.Status}}' "$new" 2>/dev/null || echo gone)
  [ "$status" = healthy ] && break
  if [ "$status" = gone ] || [ "$(docker inspect -f '{{.State.Running}}' "$new")" != true ]; then
    break
  fi
  sleep 1
done
if [ "$status" != healthy ]; then
  echo "versão nova não ficou saudável ($status); mantendo a anterior" >&2
  docker logs --tail 30 "$new" >&2 || true
  docker rm -f "$new" >/dev/null
  exit 1
fi

for c in $old; do
  [ "$c" = "$new" ] && continue
  docker stop -t 20 "$c" >/dev/null && docker rm "$c" >/dev/null
done
echo "no ar: $new (${remote:0:12})"

# Guarda as 3 imagens mais novas para rollback rápido.
docker images bnf-site --format '{{.Repository}}:{{.Tag}}' | tail -n +4 | xargs -r docker rmi >/dev/null 2>&1 || true
