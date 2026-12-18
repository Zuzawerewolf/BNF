#!/bin/bash
# Diz ao bnf-clipper (cfg "busy") se a tela está em uso. Sai 0 com o motivo quando está em uso
# e 1 quando está livre. Pensado para a máquina que também roda o Sunshine:
#
#   - o Sunshine tem cliente conectado (o último CLIENT CONNECTED/DISCONNECTED do log dele);
#   - um jogo da Steam que não é o CS2 está aberto (o CS2 é o próprio gravador);
#   - a conta do CS2 (BNF_STEAM_CONTA) está jogando CS2 em outro PC;
#   - alguém mexeu no teclado ou mouse do X há menos de BNF_IDLE_MIN minutos (padrão 10).
#
# SUNSHINE_LOG troca o caminho do log (padrão ~/.config/sunshine/sunshine.log).
set -u

# BNF_FUNDO=1: o CS2 fica aberto de fundo, atrás das outras janelas. Aí o Sunshine conectado (a
# área de trabalho com o Frigate) e alguém mexendo no PC não seguram a gravação; jogo aberto e a
# conta do CS2 em outro PC continuam segurando.
fundo=${BNF_FUNDO:-}

log=${SUNSHINE_LOG:-$HOME/.config/sunshine/sunshine.log}
if [ -z "$fundo" ] && pgrep -x sunshine >/dev/null && [ -r "$log" ]; then
  last=$(grep -oE 'CLIENT (CONNECTED|DISCONNECTED)' "$log" | tail -n 1)
  if [ "$last" = "CLIENT CONNECTED" ]; then
    echo "Sunshine com cliente conectado"
    exit 0
  fi
fi

game=$(pgrep -af 'SteamLaunch AppId=[0-9]+' | grep -oE 'AppId=[0-9]+' | grep -vx 'AppId=730' | head -n 1)
if [ -n "$game" ]; then
  echo "jogo da Steam aberto ($game)"
  exit 0
fi

# A conta que roda o CS2 (BNF_STEAM_CONTA, steam64) já está no CS2 em outro lugar: abrir aqui
# derrubaria a partida da pessoa. Só vale com o CS2 daqui fechado (aberto, quem aparece é ele).
if [ -n "${BNF_STEAM_CONTA:-}" ] && [ -n "${STEAM_API_KEY:-}" ] && ! pgrep -x cs2 >/dev/null; then
  gid=$(curl -fsS --max-time 10 -G "https://api.steampowered.com/ISteamUser/GetPlayerSummaries/v2/" \
    --data-urlencode "key=$STEAM_API_KEY" --data-urlencode "steamids=$BNF_STEAM_CONTA" 2>/dev/null |
    python3 -c 'import json,sys; p=json.load(sys.stdin)["response"]["players"]; print(p[0].get("gameid","") if p else "")' 2>/dev/null)
  if [ "$gid" = "730" ]; then
    echo "a conta do CS2 está jogando em outro PC"
    exit 0
  fi
fi

if [ -n "$fundo" ]; then
  exit 1
fi

# Tempo parado do X pela XScreenSaver (libXss), sem precisar do xprintidle.
idle=$(python3 - 2>/dev/null <<'EOF'
import ctypes, sys
x11 = ctypes.cdll.LoadLibrary("libX11.so.6")
xss = ctypes.cdll.LoadLibrary("libXss.so.1")
class Info(ctypes.Structure):
    _fields_ = [("window", ctypes.c_ulong), ("state", ctypes.c_int), ("kind", ctypes.c_int),
                ("til_or_since", ctypes.c_ulong), ("idle", ctypes.c_ulong), ("eventMask", ctypes.c_ulong)]
x11.XOpenDisplay.restype = ctypes.c_void_p
x11.XOpenDisplay.argtypes = [ctypes.c_char_p]
x11.XDefaultRootWindow.restype = ctypes.c_ulong
x11.XDefaultRootWindow.argtypes = [ctypes.c_void_p]
xss.XScreenSaverAllocInfo.restype = ctypes.POINTER(Info)
xss.XScreenSaverQueryInfo.argtypes = [ctypes.c_void_p, ctypes.c_ulong, ctypes.POINTER(Info)]
d = x11.XOpenDisplay(None)
if not d:
    sys.exit(1)
info = xss.XScreenSaverAllocInfo()
if not xss.XScreenSaverQueryInfo(d, x11.XDefaultRootWindow(d), info):
    sys.exit(1)
print(info.contents.idle // 1000)
EOF
)
# O CS2 (como todo jogo com SDL) zera o tempo parado do X enquanto está aberto. Se a última
# "mexida" foi até 1 min depois de o gravador fechar o CS2 (BNF_CS2_FECHADO, unix), foi o jogo.
if [ -n "$idle" ] && [ -n "${BNF_CS2_FECHADO:-}" ] && [ $(( $(date +%s) - idle )) -le $(( BNF_CS2_FECHADO + 60 )) ]; then
  idle=""
  quiet=1
fi
if [ -z "$idle" ]; then
  [ -n "${quiet:-}" ] || echo "não consegui ler o tempo parado do X em ${DISPLAY:-sem DISPLAY}" >&2
elif [ "$idle" -lt $(( ${BNF_IDLE_MIN:-10} * 60 )) ]; then
  echo "alguém usando o PC (mexeu há $(( idle / 60 )) min)"
  exit 0
fi
exit 1
