#!/bin/bash
# Atualiza o site sem derrubar.
#
# O container bnf-net só segura a rede e publica a porta pelo Docker; ele não muda entre versões.
# Cada versão do site entra na rede dele (--network container:bnf-net) e abre a mesma porta
# com SO_REUSEPORT. A versão nova sobe ao lado da antiga, passa no healthcheck dela mesma
# e só então a antiga é desligada. Se a nova não ficar saudável, a antiga continua.
#
# A porta precisa ser publicada pelo Docker: na loona, a chain ts-input do Tailscale descarta
# pacotes de 100.64.0.0/10 que chegam no INPUT, então rede host não recebe o proxy da NetBird.
#
# Uso: deploy.sh          # só faz algo se a main mudou
#      deploy.sh --force  # sobe de novo mesmo sem mudança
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
: "${BNF_PUBLISH:=100.105.195.180:3080:8080}"
: "${BNF_BRANCH:=main}"
SRC="$BNF_HOME/src"
STATE="$BNF_HOME/state"
ENV_FILE="$BNF_HOME/bnf.env"
HARDEN=(--user 1000:1000 --read-only --cap-drop ALL --security-opt no-new-privileges
  --log-opt max-size=10m --log-opt max-file=3 --restart unless-stopped)

host=$(hostname -s)
if [ "${host,,}" != "${BNF_HOST,,}" ]; then
  echo "deploy.sh: este script só roda na $BNF_HOST" >&2
  exit 1
fi
exec 9>"$BNF_HOME/deploy.lock"
flock -n 9 || { echo "outro deploy em andamento"; exit 0; }

git -C "$SRC" fetch -q origin "$BNF_BRANCH"
remote=$(git -C "$SRC" rev-parse "origin/$BNF_BRANCH")
running=$(docker ps --filter label=bnf.app=1 --format '{{.Label "bnf.rev"}}' | head -1)
if [ "${1:-}" != "--force" ] && [ "$remote" = "$running" ]; then
  exit 0
fi
git -C "$SRC" checkout -q --detach "$remote"
tag="bnf-site:${remote:0:12}"
echo "construindo $tag"
docker build -q -t "$tag" "$SRC" >/dev/null

if [ "$(docker inspect -f '{{.State.Running}}' bnf-net 2>/dev/null)" != true ]; then
  docker rm -f bnf-net >/dev/null 2>&1 || true
  docker tag "$tag" bnf-site:net
  docker network inspect bnf >/dev/null 2>&1 || docker network create bnf >/dev/null
  # A rede pode ter sido recriada: reaplica o firewall dela (cópia instalada, nunca a do repo).
  if [ -x /usr/local/sbin/bnf-egress ]; then sudo -n /usr/local/sbin/bnf-egress >/dev/null || echo "aviso: bnf-egress falhou" >&2; fi
  docker run -d --name bnf-net --network bnf -p "$BNF_PUBLISH" "${HARDEN[@]}" \
    --memory 16m --pids-limit 16 --no-healthcheck bnf-site:net -pause >/dev/null
fi

old=$(docker ps -a --filter label=bnf.app=1 --format '{{.Names}}')
new=bnf-a health=127.0.0.1:8191
if echo "$old" | grep -qx bnf-a; then new=bnf-b health=127.0.0.1:8192; fi
docker rm -f "$new" >/dev/null 2>&1 || true

mkdir -p "$STATE"
docker run -d --name "$new" \
  --label bnf.app=1 --label "bnf.rev=$remote" \
  --network container:bnf-net "${HARDEN[@]}" \
  --memory 256m --pids-limit 256 \
  --env-file "$ENV_FILE" -e LISTEN=:8080 -e "HEALTH_LISTEN=$health" -e DATA_DIR=/data \
  -v "$STATE:/data" \
  "$tag" >/dev/null

status=starting
for _ in $(seq 1 90); do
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

# Guarda as 3 imagens mais novas para rollback rápido; bnf-site:net fica.
docker images bnf-site --format '{{.Tag}}' | grep -vx net | tail -n +4 | sed 's/^/bnf-site:/' | xargs -r docker rmi >/dev/null 2>&1 || true
