#!/usr/bin/env bash
# Instala o gravador no usuário atual (rode como o usuário "gravador", não como root):
#   clipper/deploy/install.sh
# Compila o bnf-clipper, instala as dependências do Node, copia a unidade do systemd e cria a
# configuração de partida se ainda não existir. Não mexe em segredos.
set -euo pipefail

here="$(cd "$(dirname "$0")/.." && pwd)"
conf="$HOME/.config/bnf-clipper"
mkdir -p "$HOME/bin" "$conf" "$HOME/.config/systemd/user" "$HOME/.local/share/bnf-clipper"

for bin in go node npm ffmpeg pgrep; do
  command -v "$bin" >/dev/null || { echo "falta o programa $bin" >&2; exit 1; }
done

(cd "$here" && CGO_ENABLED=0 go build -trimpath -o "$HOME/bin/bnf-clipper" ./cmd/bnf-clipper)
(cd "$here/gc" && npm ci --omit=dev)

if [ ! -f "$conf/config.json" ]; then
  recorder=gsr
  command -v gpu-screen-recorder >/dev/null || recorder=ffmpeg  # o Debian não empacota o gsr
  "$HOME/bin/bnf-clipper" example -recorder "$recorder" \
    | sed -e "s#/opt/bnf-clipper/gc#$here/gc#" \
          -e "s#/var/lib/bnf-clipper/gc-token#$conf/gc-token#" \
          -e "s#/var/lib/bnf-clipper#$HOME/.local/share/bnf-clipper#" \
          -e "s#/home/gravador#$HOME#" > "$conf/config.json"
  echo "config criada em $conf/config.json: confira o csgo_dir e o display"
fi
if [ ! -f "$conf/env" ]; then
  umask 077
  printf 'CLIPPER_TOKEN=\nSTEAM_API_KEY=\n' > "$conf/env"
  echo "preencha $conf/env (permissão 600)"
fi

csgo="$(sed -n 's/.*"csgo_dir": "\(.*\)".*/\1/p' "$conf/config.json")"
if [ -d "$csgo/cfg" ]; then
  cp "$here/deploy/bnf_clipper.cfg" "$csgo/cfg/bnf_clipper.cfg"
  echo "bnf_clipper.cfg copiado para $csgo/cfg"
else
  echo "não achei $csgo/cfg: instale o CS2 pela Steam e rode de novo" >&2
fi

cp "$here/deploy/bnf-clipper.service" "$HOME/.config/systemd/user/"
systemctl --user daemon-reload || true
echo "pronto. Falta: token do GC (BNF_GC_TOKEN_FILE=$conf/gc-token node $here/gc/login.js),"
echo "depois: bnf-clipper check -config $conf/config.json"
