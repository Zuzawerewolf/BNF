#!/bin/bash
# Fecha a rede do BNF: o container só sai para a internet pública.
#
# Sem isto, quem rodar código no container alcança o que a loona alcança: os
# metadados da Oracle (169.254.169.254), as VPNs (WireGuard, NetBird, Tailscale),
# a rede de casa pelo wg0 e as portas do próprio host. O site só precisa falar
# com APIs públicas (Leetify, Steam, Telegram, Allstar, FACEIT, preços).
#
# Roda como root. Instale uma cópia fora do repositório (/usr/local/sbin/bnf-egress),
# para que um push na main nunca rode como root:
#   sudo install -m 755 deploy/bnf-egress.sh /usr/local/sbin/bnf-egress
#   sudo install -m 644 deploy/bnf-egress.service /etc/systemd/system/
#   sudo systemctl enable --now bnf-egress.service
# É idempotente: pode rodar quantas vezes quiser.
set -euo pipefail

net=${BNF_NETWORK:-bnf}
subnet=$(docker network inspect "$net" --format '{{range .IPAM.Config}}{{.Subnet}}{{end}}')
id=$(docker network inspect "$net" --format '{{.Id}}')
bridge=$(docker network inspect "$net" --format '{{index .Options "com.docker.network.bridge.name"}}')
[ -n "$bridge" ] || bridge="br-${id:0:12}"
[ -n "$subnet" ] || { echo "bnf-egress: rede $net sem subnet" >&2; exit 1; }

# Saída do container para outras redes (passa pelo FORWARD, chain DOCKER-USER).
iptables -N BNF-EGRESS 2>/dev/null || iptables -F BNF-EGRESS
iptables -A BNF-EGRESS -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A BNF-EGRESS -d "$subnet" -j RETURN
# O resolvedor da Oracle é o mesmo IP dos metadados: só a porta 53 passa.
iptables -A BNF-EGRESS -d 169.254.169.254 -p udp --dport 53 -j RETURN
iptables -A BNF-EGRESS -d 169.254.169.254 -p tcp --dport 53 -j RETURN
for dst in 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 100.64.0.0/10 169.254.0.0/16 127.0.0.0/8 224.0.0.0/4; do
  iptables -A BNF-EGRESS -d "$dst" -j DROP
done
iptables -A BNF-EGRESS -j RETURN
iptables -C DOCKER-USER -s "$subnet" -j BNF-EGRESS 2>/dev/null || iptables -I DOCKER-USER -s "$subnet" -j BNF-EGRESS

# Conexão nova do container para o próprio host (INPUT): nenhuma. O DNS do Docker
# responde de dentro do container, então não precisa de porta no host.
iptables -N BNF-HOST 2>/dev/null || iptables -F BNF-HOST
iptables -A BNF-HOST -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A BNF-HOST -j DROP
iptables -C INPUT -i "$bridge" -j BNF-HOST 2>/dev/null || iptables -I INPUT -i "$bridge" -j BNF-HOST

echo "bnf-egress: $net $subnet ($bridge) fechada"
