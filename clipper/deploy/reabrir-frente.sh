#!/bin/sh
# Reabre a janela do Frigate quando o Chromium dela para de desenhar com o CS2 aberto
# (cs2.front_fix). O Chromium sobe por systemd-run, fora do serviço do gravador, para não
# morrer junto quando o gravador reinicia.
perfil="${FRENTE_PERFIL:-$HOME/.config/chromium-frigate}"
lancador="${FRENTE_LANCADOR:-$HOME/.local/bin/frigate-ao-vivo.sh}"
pkill -f "user-data-dir=$perfil" || true
for _ in $(seq 1 20); do
  pgrep -f "user-data-dir=$perfil" >/dev/null || break
  sleep 1
done
pkill -9 -f "user-data-dir=$perfil" || true
exec systemd-run --user --collect --quiet --unit="frente-$(date +%s)" "$lancador"
