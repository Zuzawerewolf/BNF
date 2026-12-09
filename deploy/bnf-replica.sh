#!/bin/bash
# Copia o state da líder (loona) para a réplica (krystal). Roda na líder, a cada 30 s.
#
# A réplica serve o site com esse state montado só leitura (BNF_ROLE=follower) e nunca
# escreve nele; quem escreve é só a líder. A chave em ~/.ssh/bnf_replica só roda
# "rrsync -wo ~/bnf-site/state/" na réplica (authorized_keys com restrict e from=).
#
# Configuração em $BNF_HOME/replica.env (fora do repositório):
#   BNF_REPLICA=zuza@167.234.249.2
# Sem BNF_REPLICA, não faz nada.
set -euo pipefail

: "${BNF_HOME:=/home/zuza/bnf-site}"
: "${BNF_REPLICA_KEY:=$HOME/.ssh/bnf_replica}"
if [ -z "${BNF_REPLICA:-}" ]; then
  exit 0
fi

exec 9>"$BNF_HOME/replica.lock"
flock -n 9 || exit 0

# --delay-updates troca os arquivos todos no fim, cada um por rename: a réplica nunca lê um
# arquivo pela metade, e o inode novo é o que ela usa para perceber a mudança.
# As travas e a caixa de ideias ficam de fora: são só da líder. As demos do Overwatch também:
# são grandes (até centenas de MB cada) e a cada 30 s pesariam; na réplica o download espera a líder.
rsync -a --delete --delay-updates \
  --exclude '*.lock' --exclude '*.tmp' --exclude '.~tmp~/' --exclude 'sugestoes.jsonl' --exclude '/overwatch/' \
  -e "ssh -i $BNF_REPLICA_KEY -o BatchMode=yes -o ConnectTimeout=10 -o ServerAliveInterval=10" \
  "$BNF_HOME/state/" "$BNF_REPLICA:./"
