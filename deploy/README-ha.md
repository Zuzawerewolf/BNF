# Alta disponibilidade

```
Cloudflare → renamon (Nginx Proxy Manager, cache)
               ├─ loona   100.105.195.180:3080  líder: busca os dados, roda a bot e o aviso
               └─ krystal 100.105.7.33:3080     réplica: só serve o site (backup do upstream)
```

Tudo entre as máquinas passa pela NetBird, menos a cópia do state (abaixo).

## Papéis

- **Líder (loona)**: `BNF_ROLE=leader` (padrão). Pega a trava `leader.lock`, busca Leetify,
  Steam, Allstar e FACEIT, roda a bot do Telegram e grava o state.
- **Réplica (krystal)**: `BNF_ROLE=follower`. Monta o state **só leitura**, nunca vira líder e
  nunca roda a bot (o Telegram só aceita um polling por token). Refaz o site quando
  `cache.json`, `subs.json`, `mix.json` ou `overwatch.json` mudam. Caixa de ideias desligada e envio
  de clipe e de demo pausado (com aviso), porque o que fosse gravado ali seria sobrescrito pela
  cópia. As demos do Overwatch não são copiadas (são grandes); o download delas espera a líder.

Se a loona cair, a renamon passa o tráfego para a krystal sozinha: o site continua no ar com os
dados da última cópia; a bot e as buscas param até a loona voltar.

## Cópia do state (loona → krystal)

`bnf-replica.timer` na loona roda `deploy/bnf-replica.sh` a cada 30 s: `rsync --delete
--delay-updates` de `~/bnf-site/state/` para a krystal, por SSH no IP público da krystal.

Por que não pela NetBird: na loona a chain `ts-input` do Tailscale descarta tudo de
100.64.0.0/10 que não chega pelo `tailscale0`, inclusive as respostas da NetBird. A porta do
site só funciona porque é publicada pelo Docker (FORWARD, não INPUT).

A chave `~/.ssh/bnf_replica` da loona está no `authorized_keys` da krystal com
`restrict,from="147.15.101.89",command="/usr/bin/rrsync -wo /home/zuza/bnf-site/state/"`:
só consegue escrever naquele diretório.

Config na loona: `~/bnf-site/replica.env` com `BNF_REPLICA=zuza@167.234.249.2`.

## Deploy

Cada máquina tem o seu `bnf-site-deploy.timer` (a cada minuto) e constrói a própria imagem a
partir da `main`, **só depois do CI do commit ficar verde** (GitHub Actions, `ci_status` no
`deploy.sh`). Commit com CI ou build quebrado vai para `~/bnf-site/failed-revs` e não é
tentado de novo; `deploy.sh --force` sobe mesmo assim.

Na krystal, `~/bnf-site/deploy.env`:

```
BNF_HOST=krystal
BNF_ROLE=follower
BNF_UID=1001
BNF_PUBLISH=100.105.7.33:3080:8080
```

Cada container do site tem `--memory 4g --memory-swap 4g` e `GOMEMLIMIT=3GiB`.

## Proxy (renamon)

`/opt/stacks/nginx2/data/nginx/custom/http_top.conf` define o upstream `bnf_backend` (loona,
krystal como `backup`) e o IP real do visitante (`$bnf_client_ip`, só confiando no
`CF-Connecting-IP` quando a conexão vem da Cloudflare). O proxy host 15 usa os dois.
