# Bad News Furs 🐾

Ranking de CS2 da matilha Bad News Furs, no ar em [badnewsfurs.com.br](https://badnewsfurs.com.br). Mostra a Nota do Grupo, Premier, Aim, as métricas do Leetify, mapas, duplas e as últimas partidas, e vem com a Perfeitinha ([@aperfeitinhabot](https://t.me/aperfeitinhabot)), a bot do Telegram que avisa quando alguém vira o topo, faz ACE ou emenda sequência.

A ideia e a primeira versão são do [zinnk](https://github.com/viniciusnxar/BNF). Este fork reescreve o site em Go para nenhuma página esperar o Leetify.

## Como funciona

- Um processo só, escrito em Go e sem dependências fora da biblioteca padrão.
- Em segundo plano, a cada 10 minutos, ele busca `/v3/profile` e `/v3/profile/matches` de cada amigo, com no máximo 2 chamadas simultâneas ao Leetify, 300 ms entre elas e nova tentativa em 429/5xx respeitando `Retry-After`. Nome e avatar vêm do `GetPlayerSummaries` da Steam.
- Com os dados, ele renderiza todas as páginas, comprime em gzip e troca o conjunto inteiro de uma vez. Uma visita lê HTML pronto da memória, com ETag e 304.
- A página Clips mostra também os clipes que a matilha manda pela bot ou pelo formulário `/enviar` (veja "Clipes da galera").
- A página Clips pede ao Allstar os highlights de CS2 só de quem está em `data/friends.json`, na ordem que o Allstar considera melhor, com no máximo quatro por pessoa. Não usa chave. Se a busca falha, ficam os clips anteriores. O convite do time da matilha no Allstar fica nessa página.
- O cache em disco (`DATA_DIR/cache.json`) faz o site voltar na hora quando o processo reinicia.
- Sem CDN externa e com CSP fechado. O único script copia o link do clip e, na home, toca os vídeos de dois em dois (um por vez no celular). As fontes ficam no próprio site, e as imagens só vêm da CDN de avatares da Steam.
- Na troca de versão, as duas instâncias dividem a porta (`SO_REUSEPORT`) e uma trava em `DATA_DIR/leader.lock` garante que só uma delas busque dados e rode a bot. Cada instância tem o próprio `/healthz` em `HEALTH_LISTEN`.

## Diretrizes do Leetify

- O logo "Data provided by Leetify" leva para leetify.com, na versão preta no tema claro e na branca no escuro, sem alterações.
- Toda página de jogador tem o link **View on Leetify**.
- As métricas do Leetify aparecem com o nome em inglês e o valor como a API entrega, sem reescalar nem recalcular. O que é conta nossa (Nota do Grupo, K/D recente, aces, mapas, duplas) leva a marca `nossa`.
- O cache dura no máximo 8 horas. Perfil que fica privado ou some da API é apagado na busca seguinte, e não guardamos histórico.

## Rodar localmente

```sh
cp .env.example /algum/lugar/bnf.env   # preencha as chaves, chmod 600
set -a; . /algum/lugar/bnf.env; set +a
LISTEN=127.0.0.1:8080 DATA_DIR=./data-local go run ./cmd/bnf
```

| Variável | Padrão | Para quê |
| --- | --- | --- |
| `LEETIFY_API_KEY` | | chave da Leetify Public API |
| `LEETIFY_API_KEY_2` | | segunda chave da mesma API; mediana quando os números divergem |
| `STEAM_API_KEY` | | nome e avatar dos amigos |
| `TELEGRAM_BOT_TOKEN` | | liga a bot; sem ele, só o site |
| `TELEGRAM_BOT_USERNAME` | | link da bot no site (botão de mandar clipe) |
| `TELEGRAM_ADMINS` | | ids do Telegram, separados por vírgula, que podem apagar qualquer clipe mandado e trocar vínculo do `/eusou` |
| `LISTEN` | `:8080` | endereço e porta |
| `DATA_DIR` | `./data-local` | cache, estado da bot e trava |
| `BASE_URL` | `https://badnewsfurs.com.br` | links nas mensagens da bot |
| `REFRESH_INTERVAL` | `10m` | intervalo entre buscas (mínimo `1m`) |
| `HEALTH_LISTEN` | | `/healthz` só desta instância |
| `FRIENDS_FILE` | `data/friends.json` embutido | lista de amigos alternativa |

Para incluir alguém, adicione `{"nome": "...", "steam64_id": "7656119..."}` em `data/friends.json`. A pessoa precisa ter entrado uma vez em leetify.com com a Steam e deixado o perfil público. O campo opcional `telegram` é o @ (ou o id numérico) de quem está no grupo: a Perfeitinha só marca a pessoa no clipe da semana quando isso está preenchido, porque o Telegram não liga a conta da Steam a um membro do grupo.

## Testes

```sh
go vet ./... && go test -race ./...
go test -run '^$' -bench . ./internal/web/
```

Os testes sobem um Leetify, uma Steam e um Telegram falsos (`internal/fake`) com dados inventados e passam pelo caminho inteiro: busca, cache, Nota do Grupo, ranks, HTML, servidor e avisos da bot. O `Dockerfile` roda essa bateria antes de gerar a imagem.

## Deploy

O servidor tem o fork clonado em `~/bnf-site/src`, as chaves em `~/bnf-site/bnf.env` (600) e os dados em `~/bnf-site/state`. O `deploy/bnf-site-deploy.timer` confere a `main` a cada 1 minuto. Quando ela muda, o `deploy/deploy.sh` faz o seguinte:

1. Constrói a imagem, e os testes rodam no build.
2. Sobe a versão nova dentro da rede do container `bnf-net`, que publica a porta e não muda entre versões.
3. Espera o healthcheck da própria instância nova.
4. Só então desliga a antiga. Se a nova não ficar saudável, a antiga continua no ar.

As duas versões dividem a porta com `SO_REUSEPORT`, então a troca não derruba conexão. Para voltar uma versão, rode `git -C ~/bnf-site/src checkout <commit>` e depois `deploy.sh --force`.

## Bot

Comandos: `/menu`, `/clips`, `/enviar`, `/clip`, `/mix`, `/placar`, `/eusou`, `/top`, `/rank aim`, `/jogador nome`, `/partidas`, `/mapas`, `/dupla`, `/meme`, `/assinar`, `/parar`, `/ajuda`. O privado e o grupo têm listas próprias de comando. Os botões editam a própria mensagem em vez de mandar outra, para o grupo não encher.

Num grupo, alguém manda `/assinar` uma vez e a Perfeitinha passa a avisar por lá, inclusive o clip da semana. A escolha compara kills, clutch e headshot dentro de sete dias, sem view e sem o bônus de gravação do Allstar. Cada clip novo sai no próprio vídeo, sem capa. O da semana vai primeiro e os outros vêm logo atrás, uma vez por semana. Se ninguém clipou nesses sete dias, vale a última semana em que houve clip, e o que já foi enviado não se repete. Ler os clips públicos não usa a API paga.

### Clipes da galera

Além do Allstar, a matilha manda clipe à mão:

- **Na bot:** no privado, arrastar o vídeo (até 20 MB, limite do Telegram para bots) ou colar um link do YouTube, Medal, Twitch e afins. A legenda vira o título. No grupo, responder o vídeo ou o link com `/enviar`. A bot pergunta de quem é a jogada com botões, e quem mandou pode apagar.
- **No site:** `/enviar` abre o formulário só com o link que a bot manda (`/enviar` no privado). O link é assinado, é de quem pediu e vale 2 horas. Aceita vídeo de até 90 MB ou link.
- Só manda quem está num grupo assinado (a bot confere com `getChatMember`), quem se ligou pelo `/eusou` ou quem está em `TELEGRAM_ADMINS`. São no máximo 15 por pessoa a cada 24 horas e 300 no total.
- Os clipes ficam em `DATA_DIR/subs.json` e os vídeos em `DATA_DIR/subs/`. O site entrega em `/m/<id>.mp4`. A chave dos links fica em `DATA_DIR/subs.key`.
- A bot não posta clipe mandado no grupo sozinha. Para mostrar, usa o Encaminhar do site ou o modo inline.

`/clips` passa os clipes com setas (◀ 🎲 ▶) editando o mesmo vídeo, e `/clips nome` mostra os de uma pessoa. `/eusou nick` liga a conta do Telegram ao nick, para a bot marcar a pessoa e os clipes saírem no nome dela; o campo `telegram` do `friends.json` continua valendo.

Modo inline: escrever `@aperfeitinhabot ace` em qualquer chat lista os clipes que batem para mandar ali. Precisa ligar uma vez no BotFather com `/setinline`.

### Mix

- `/mix hoje 22h mirage` abre a lista no grupo. `2x2`, `3x3` ou `4x4` mudam o tamanho do time; sem isso é 5x5. O nome do mapa vira o mapa do mix.
- Qualquer pessoa do grupo entra no ✋ e sai no 🚪. Quem não tem Telegram entra com `/mix add Nome`. Quem não está no `friends.json` entra como convidado, com a mediana da Nota do Grupo no sorteio.
- O 🎲 sorteia os times pela Nota do Grupo: ordena com um pouco de ruído, distribui em serpentina e troca pares enquanto a diferença entre os times cair. Com gente para 3 times sai rei da mesa; com 4, semifinal e final. Quem chegou por último e não cabe fica na reserva. Antes do primeiro placar dá para sortear de novo ou voltar para a lista.
- O placar entra pelo botão do time que ganhou, por `/placar 13 9` (na ordem do jogo) ou sozinho: a cada busca no Leetify, a bot procura uma partida que terminou depois do sorteio com gente dos dois times. ↩️ desfaz o último placar.
- Clipe mandado por quem jogou, até 12 horas depois do sorteio, entra na página do mix. O botão "Não é do mix" tira.
- O cartão do mix é uma mensagem só, editada a cada clique. O site mostra a lista em `/mix` e cada mix em `/mix/<id>`. Os dados ficam em `DATA_DIR/mix.json`.

## Licença

AGPL-3.0, como o projeto original. Os dados são do [Leetify](https://leetify.com/), e os ícones de mapa e de patente são da Valve.
