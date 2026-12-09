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

# aviso_ip é o endereço da VPN da casa, ou o da interface WireGuard wg*.
# wt0 e tailscale ficam de fora: é por ali que o site público sai.
aviso_ip() {
  local ip dev
  ip=$(ip -4 -o addr show | awk '$4 ~ /^10\.147\.18\./ { split($4,a,"/"); print a[1]; exit }')
  if [ -n "$ip" ]; then
    printf '%s\n' "$ip"
    return 0
  fi
  ip=$(ip -4 -o addr show | awk '$2 ~ /^wg/ { split($4,a,"/"); print a[1]; exit }')
  if [ -n "$ip" ]; then
    printf '%s\n' "$ip"
    return 0
  fi
  return 1
}

aviso_segredo() {
  if ! grep -q '^AVISO_SEGREDO=.' "$ENV_FILE"; then
    (umask 077; printf 'AVISO_SEGREDO=%s\n' "$(openssl rand -base64 32)" >> "$ENV_FILE")
    chmod 600 "$ENV_FILE"
  fi
}

# aviso_sobe publica a página só no IP da VPN. Não mexe no container do site.
aviso_sobe() {
  local tag="$1" ip sec cur_img cur_ip running ok
  ip=$(aviso_ip || true)
  if [ -z "$ip" ]; then
    echo "aviso: sem IP em 10.147.18.0/24 nem em wg*; UI não publicada"
    return 0
  fi
  aviso_segredo
  cur_img=$(docker inspect -f '{{.Config.Image}}' bnf-aviso 2>/dev/null || true)
  cur_ip=$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' bnf-aviso 2>/dev/null | sed -n 's/^AVISO_IP=//p' || true)
  running=$(docker inspect -f '{{.State.Running}}' bnf-aviso 2>/dev/null || echo false)
  if [ "$cur_img" = "$tag" ] && [ "$cur_ip" = "$ip" ] && [ "$running" = "true" ]; then
    return 0
  fi
  sec=$(mktemp)
  chmod 600 "$sec"
  grep '^AVISO_SEGREDO=' "$ENV_FILE" > "$sec"
  docker rm -f bnf-aviso >/dev/null 2>&1 || true
  docker run -d --name bnf-aviso --network host \
    --label bnf.aviso=1 \
    "${HARDEN[@]}" \
    --memory 64m --pids-limit 64 \
    --env-file "$sec" \
    -e AVISO_IP="$ip" -e AVISO_PORT=8791 -e DATA_DIR=/data -e "HEALTH_LISTEN=${ip}:8791" \
    -v "$STATE:/data" \
    "$tag" -aviso >/dev/null
  rm -f "$sec"
  ok=0
  for _ in $(seq 1 30); do
    if curl -fsS --max-time 2 "http://${ip}:8791/healthz" >/dev/null; then
      ok=1
      break
    fi
    sleep 1
  done
  if [ "$ok" != 1 ]; then
    echo "aviso: a UI não ficou de pé; o site segue no ar" >&2
    docker logs --tail 20 bnf-aviso >&2 || true
    return 1
  fi
  if ss -lnt | grep -E '0\.0\.0\.0:8791|\[::\]:8791' >/dev/null; then
    echo "aviso escutou fora da VPN; desligando" >&2
    docker rm -f bnf-aviso >/dev/null
    return 1
  fi
  echo "aviso na VPN ${ip}:8791"
}

git -C "$SRC" fetch -q origin "$BNF_BRANCH"
remote=$(git -C "$SRC" rev-parse "origin/$BNF_BRANCH")
running=$(docker ps --filter label=bnf.app=1 --format '{{.Label "bnf.rev"}}' | head -1)
tag="bnf-site:${remote:0:12}"
if [ "${1:-}" != "--force" ] && [ "$remote" = "$running" ]; then
  aviso_sobe "$tag" || echo "aviso: a UI não subiu; o site segue no ar" >&2
  exit 0
fi
git -C "$SRC" checkout -q --detach "$remote"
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
  --memory 768m --pids-limit 256 -e GOMEMLIMIT=600MiB \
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
aviso_sobe "$tag" || echo "aviso: a UI não subiu; o site segue no ar" >&2

# Guarda as 3 imagens mais novas para rollback rápido; bnf-site:net fica.
docker images bnf-site --format '{{.Tag}}' | grep -vx net | tail -n +4 | sed 's/^/bnf-site:/' | xargs -r docker rmi >/dev/null 2>&1 || true
