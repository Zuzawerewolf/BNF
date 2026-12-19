# Bad News Furs 🐾

Ranking de CS2 da matilha Bad News Furs, no ar em [badnewsfurs.com.br](https://badnewsfurs.com.br). Mostra a Nota do Grupo, Premier, Aim, as métricas do Leetify, mapas, duplas e as últimas partidas, e vem com a Perfeitinha ([@BadNewsFursapp](https://t.me/BadNewsFursapp)), a bot do Telegram que avisa quando alguém vira o topo, faz ACE ou emenda sequência.

A ideia e a primeira versão são do [zinnk](https://github.com/viniciusnxar/BNF). O [gw](https://github.com/JoaoGW) fez os pesos novos da Nota do Grupo, as análises do perfil, as cartas FIFA e os efeitos de gelo e fogo. Este fork reescreve o site em Go para nenhuma página esperar o Leetify.

## Como funciona

- Um processo só, escrito em Go e sem dependências fora da biblioteca padrão.
- Em segundo plano, a cada 10 minutos, ele busca `/v3/profile` e `/v3/profile/matches` de cada amigo, com no máximo 2 chamadas simultâneas ao Leetify, 300 ms entre elas e nova tentativa em 429/5xx respeitando `Retry-After`. Nome e avatar vêm do `GetPlayerSummaries` da Steam.
- Com os dados, ele renderiza todas as páginas, comprime em gzip e troca o conjunto inteiro de uma vez. Uma visita lê HTML pronto da memória, com ETag e 304. O HTML sai com `Cache-Control: public, no-cache, stale-if-error=86400`: o navegador e o cache do proxy sempre confirmam com o ETag antes de mostrar, então a home e o perfil nunca saem de atualizações diferentes.
- O pódio da home tem dois: a Nota do Grupo e as Melhores partidas (`internal/stats/best.go`). Entre as últimas 150 partidas únicas da matilha, sem Wingman e sem cheater, vale o maior Leetify Rating de cada pessoa, e ninguém aparece duas vezes. A troca entre os dois é um par de radios com CSS, sem JS. O 1º de cada pódio ganha uma faixa de luz de tempos em tempos (some com `prefers-reduced-motion`).
- A página Clips mostra também os clipes que a matilha manda pela bot ou pelo formulário `/enviar` (veja "Clipes da galera").
- A página Partidas (`/partidas`) lista as últimas 300 partidas da matilha, com filtro por quem jogou, modo, mapa, resultado e período, e ordem por nota, kills ou placar apertado. O filtro roda no navegador (`clip.js`) e fica no endereço (`#p=...&o=best`), para mandar o link. A partida que o gravador leu ganha o link 🎬 para os lances dela em `/lances`.
- A capa de cada clipe guardado (`/m/<id>.jpg`) leva o logo da BNF e vira a miniatura do vídeo no Telegram. O clipe do gravador que já tinha subido com a miniatura preta sobe de novo uma vez, com a capa.
- A página Clips pede ao Allstar os highlights de CS2 só de quem está em `data/friends.json`, na ordem que o Allstar considera melhor, com no máximo 24 por pessoa (quem fica de fora do ranking da matilha ganha uma busca só sua). A grade abre com 24 e tem um "Mostrar mais". Não usa chave. Se a busca falha, ficam os clips anteriores. O convite do time da matilha no Allstar fica nessa página.
- O cache em disco (`DATA_DIR/cache.json`) faz o site voltar na hora quando o processo reinicia.
- Sem CDN externa e com CSP fechado. Os scripts são próprios (nada de biblioteca): `clip.js` cuida da aba Clips (filtros, busca, ordem, play, copiar link), do formulário `/enviar` e da home (vídeos de dois em dois, um por vez no celular), e `charts.js` dá tooltip, troca de métrica e de período aos gráficos SVG do perfil, que o Go já entrega prontos. As fontes ficam no próprio site, e as imagens só vêm da CDN de avatares da Steam.
- Na troca de versão, as duas instâncias dividem a porta (`SO_REUSEPORT`) e uma trava em `DATA_DIR/leader.lock` garante que só uma delas busque dados e rode a bot. Cada instância tem o próprio `/healthz` em `HEALTH_LISTEN`.

## Diretrizes do Leetify

- O logo "Data provided by Leetify" leva para leetify.com, na versão preta no tema claro e na branca no escuro, sem alterações.
- Toda página de jogador tem o link **View on Leetify**.
- As métricas do Leetify aparecem com o nome em inglês e o valor como a API entrega, sem reescalar nem recalcular. O que é conta nossa (Nota do Grupo, HLTV Rating 1.0, ADR, K/D recente, aces, mapas, duplas) leva a marca `BNF 1.2` (a versão fica só em `stats.Version`). O que vem da Steam leva a marca `Steam`.
- O cache dura no máximo 8 horas. Perfil que fica privado ou some da API é apagado na busca seguinte, e não guardamos histórico. A única exceção é o `DATA_DIR/rating4.json` do bônus permanente da Nota do Grupo: só o steam64, a data, o valor e o id da partida de quem conquistou.

## Nota do Grupo

A conta fica em `internal/stats/score.go`, e a página `/nota` mostra a tabela inteira.

1. Cada componente vira 0–100 numa régua fixa (não depende da matilha), travando nas pontas. Quando menor é melhor, a régua é invertida.
2. A base é a média com peso: Premier Peak 1,5; Premier da temporada 1,4; HLTV Rating 1,35; Leetify Rating, FACEIT Elo e Tempo de jogo no CS 1,3; Multikills e Patente por mapa 1,25; Flashbangs Leading to Kill 1,2; Aim, Head Accuracy e Preaim 1,15; Utility e Positioning 1,1; Win Streak e Reaction Time 1,05; e 1 para Spray Accuracy, Counter-Strafing, Trade Kill Success, Teammates Flashed per Flashbang e Winrate. Componente sem dado sai da conta junto com o peso, menos o FACEIT: quem não tem conta como 700 de Elo.
3. Bônus de volume: `6 × partidas ÷ (partidas + 250)`, com o total de partidas do Leetify.
4. Bônus de 0,5 por item marcado como "melhor que a média" nos blocos "Números do Leetify" e "Nas partidas recentes" do perfil (13 itens, até 6,5 pontos). A comparação fica em `internal/stats/compare.go` e é a mesma que o perfil usa para o rótulo.
5. Quem está sem Premier perde 30 pontos.
6. Ajustes da BNF 1.2 (`internal/stats/nota12.go`), por cima da nota dos passos 1 a 5:
   - Bônus permanente de 1,5 (`Rating4Bonus`) para quem teve Leetify Rating ≥ 4.0 (`Rating4Min`) em algum ponto do "Partida a partida" (a série reconstruída de `fillLeetify`). Quem conquista vai para `DATA_DIR/rating4.json` (steam64, data, valor e partida; `store.Rating4Book`, gravação atômica, só cresce), então o bônus fica depois que a partida sai da janela do `/matches`. A gravação espera 24 h depois da partida que fechou o ponto (`Rating4Settle`, o prazo para marcar cheater); até lá o bônus vale pela série. Só a líder grava, com `rating4.lock` (flock) para as duas instâncias da troca de versão não se atropelarem; arquivo ilegível não é sobrescrito e vai uma vez por conteúdo para um `rating4.json.bak-<data>`. A réplica recebe o arquivo pela cópia do state (`deploy/bnf-replica.sh`).
   - Bônus de 0,3 (`RankTopBonus`) por rank de `/ranks` em que o jogador está no TOP 5 (`RankTopN`), somado sem teto. Empate divide a posição, como no perfil (1 + quantos têm valor melhor), então quem empata com o 5º também ganha; em Aces e Horas nas últimas 2 semanas (`ZeroIsNone`) valor 0 não dá bônus. Vale e só para quem está na matilha ranqueada. Não dão bônus: Nota do Grupo, Winrate, Teammates Flashed per Flashbang, Partidas na semana, Anos de Steam, K/D de carreira e HS% de carreira (`NoTopBonus`).
   - Punição de 5 (`PunishPoints`) para quem fez 3 kills ou menos (`PunishKills`) numa partida 5x5 em que jogou pelo menos 6 rounds (`PunishMinRounds`), enquanto tiver jogado menos de 5 partidas (`PunishMatches`) depois dela. Só vale para quem está no TOP 10 (`PunishTopN`) da Nota do Grupo, com a posição contada pela nota sem a punição e olhada a cada montagem: abaixo do TOP 10 ou fora do ranking não há punição, e quem entra no TOP 10 enquanto ainda faltam partidas cumpre o que falta. Outra partida ruim não acumula: a contagem recomeça dela. Wingman e partida com menos de 6 rounds jogados não punem, mas contam nas 5 de quem já está punido. Partida nova com a detecção de cheater pendente (sem a partida completa ou sem o Aim de algum adversário, `stats.DetectionPending`) também não pune nos primeiros 30 min (`PunishHold`, o mesmo prazo do aviso da bot); partida sem rounds é falta de dado e não conta. Sai de `Player.Matches`, então partida com cheater não dispara nem conta.
   - Punição e bônus de ranking aparecem num selo ao lado do nome (rank da Nota do Grupo em `/ranks` e perfil; a home não mostra selo), com o que falta. Nenhum dos três entra nas médias do "melhor que a média", e o ranking da Nota do Grupo é refeito com a nota final.
7. A nota fica entre 10 e 100.

Premier Peak, HLTV Rating 1.0, Multikills, Patente por mapa e Win Streak são contas nossas. Multikills são os rounds com 3 kills ou mais a cada 100 rounds do `/matches` (régua 0 a 8). O Peak é o maior Premier entre o atual e as partidas recentes, porque a API não manda o pico e o cache não guarda histórico. A Patente por mapa faz o mesmo no Competitivo, em Ancient, Anubis, Cache, Dust II, Inferno, Mirage e Nuke: em cada mapa vale o maior entre `ranks.competitive` e o rank das partidas do Competitivo daquele mapa em `recent_matches`, e a nota usa a média dos mapas com patente (régua 0 a 18, Global Elite). O tempo de jogo são as horas de CS2 da Steam (régua 0 a 4.000 h). O FACEIT Elo vem da FACEIT Data API (`games.cs2.faceit_elo`) e, sem ela, do `ranks.faceit_elo` do Leetify, numa régua de 0 a 2.001 (acima disso vale 100); é o mesmo número do card "FACEIT Elo" do perfil. O HLTV usa a fórmula pública do 1.0 sobre as partidas do `/matches`. A sequência sai das partidas recentes. Partida marcada como "tinha cheater" sai antes de chegar na conta.

Quem tem `"fora_do_ranking": true` no `data/friends.json` continua com perfil no site e com nota própria (`stats.ScoreOutside`: mesma fórmula, contra a média da matilha ranqueada), que só aparece no perfil e vale no sorteio do mix. Não tem posição e fica fora da média da matilha (o "melhor que a média"), de `/ranks`, da lista "A matilha toda", dos pódios, dos destaques, dos fatos, do alfa e da tabela de cada mapa e dos prêmios do resumo mensal da bot. As partidas continuam no feed. A mediana do mix, usada para quem não tem nota, também é só da matilha ranqueada.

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
| `STEAM_API_KEY` | | nome, avatar, horas, carreira, inventário e quem está jogando |
| `FACEIT_API_KEY` | | chave de servidor da FACEIT Data API; liga nível, Elo e carreira da FACEIT |
| `TELEGRAM_BOT_TOKEN` | | liga a bot; sem ele, só o site |
| `TELEGRAM_BOT_USERNAME` | | link da bot no site (botão de mandar clipe) |
| `DISCORD_BOT_TOKEN` | | liga a bot no Discord; sem ele, a bot procura `DATA_DIR/discord.token` a cada minuto |
| `OVERWATCH_MAX_MB` | `95` | tamanho máximo de uma demo do Overwatch (abaixo dos 100 MB da Cloudflare) |
| `TELEGRAM_ADMINS` | | ids do Telegram, separados por vírgula, que podem apagar qualquer clipe mandado e trocar vínculo do `/eusou` |
| `LISTEN` | `:8080` | endereço e porta |
| `DATA_DIR` | `./data-local` | cache, estado da bot e trava |
| `BASE_URL` | `https://badnewsfurs.com.br` | links nas mensagens da bot |
| `REFRESH_INTERVAL` | `10m` | intervalo entre buscas (mínimo `1m`) |
| `HEALTH_LISTEN` | | `/healthz` só desta instância |
| `FRIENDS_FILE` | `data/friends.json` embutido | lista de amigos alternativa |

Para incluir alguém, adicione `{"nome": "...", "steam64_id": "7656119..."}` em `data/friends.json`, ou deixe a pessoa entrar sozinha pela bot com `/matilha` (veja "Entrar pela bot"). A pessoa precisa ter entrado uma vez em leetify.com com a Steam e deixado o perfil público. O campo opcional `telegram` é o @ (ou o id numérico) de quem está no grupo: a Perfeitinha só marca a pessoa no clipe da semana quando isso está preenchido, porque o Telegram não liga a conta da Steam a um membro do grupo. É também esse campo, junto com o `/eusou`, que libera quem pode marcar partida com cheater (veja abaixo).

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

O container roda sem root, com disco só de leitura, sem capabilities e com limite de memória e de processos, e só monta `~/bnf-site/state`. A rede dele (`bnf`) só sai para a internet pública: `deploy/bnf-egress.sh` bloqueia redes privadas, VPNs, os metadados da Oracle (deixa só o DNS em 169.254.169.254:53) e conexão nova para o próprio host. Ele roda instalado em `/usr/local/sbin/bnf-egress` pelo `bnf-egress.service`, nunca direto do repositório, para que um push não rode como root.

As duas versões dividem a porta com `SO_REUSEPORT`, então a troca não derruba conexão. Para voltar uma versão, rode `git -C ~/bnf-site/src checkout <commit>` e depois `deploy.sh --force`.

## Bot

Comandos: `/menu`, `/cheater` (só da matilha, no privado), `/overwatch`, `/clips`, `/enviar`, `/clip`, `/mix`, `/placar`, `/eusou`, `/matilha`, `/demos` (só no privado), `/top`, `/rank aim`, `/jogador nome`, `/partidas`, `/mapas`, `/dupla`, `/meme`, `/assinar`, `/parar`, `/ajuda`. O privado e o grupo têm listas próprias de comando. Os botões editam a própria mensagem em vez de mandar outra, para o grupo não encher.

Num grupo, alguém manda `/assinar` uma vez e a Perfeitinha passa a avisar por lá, inclusive o clip da semana. A escolha compara kills, clutch e headshot dentro de sete dias, sem view e sem o bônus de gravação do Allstar. Cada clip novo sai no próprio vídeo, sem capa. O da semana vai primeiro e os outros vêm logo atrás, uma vez por semana. Se ninguém clipou nesses sete dias, vale a última semana em que houve clip, e o que já foi enviado não se repete. Ler os clips públicos não usa a API paga.

### Entrar pela bot

`/matilha <link do perfil da Steam> [nick]` põe a própria pessoa na matilha, sem mexer no `friends.json`.

- Só entra quem está num grupo que assinou a Perfeitinha (a bot confere com `getChatMember` na hora, sem cache) ou quem está em `TELEGRAM_ADMINS`. Funciona no privado e no grupo.
- Aceita o link `steamcommunity.com/profiles/7656119...`, o link do Leetify, o steam64 e o link de apelido `steamcommunity.com/id/...`, que a bot troca pelo steam64 com o `ResolveVanityURL` da Steam (precisa do `STEAM_API_KEY`). Sem nick, vale o nome na Steam, limpo e cortado em 32 letras.
- Não entra steam64 nem nick (sem diferenciar maiúsculas) que já estejam na matilha, e cada conta do Telegram põe uma pessoa só. Quem entra já fica ligado ao Telegram, como se tivesse mandado `/eusou`. São no máximo 5 tentativas a cada 10 minutos por pessoa e 40 entradas pela bot (`friends.JoinedMax`).
- Admin pode pôr outra pessoa (a conta dele não fica ligada a ela; quem entrou manda `/eusou`) e tirar quem entrou pela bot com `/matilha tirar nick`. Quem está no `friends.json` só sai pelo arquivo.
- As entradas ficam em `DATA_DIR/matilha.json` (gravação atômica; arquivo ilegível não é sobrescrito e vai para `matilha.json.bak`). Na montagem do site, a lista é o `friends.json` mais esse arquivo; se alguém estiver nos dois, vale o `friends.json`. Ao entrar ou sair alguém, a líder adianta a busca no Leetify, então a pessoa aparece no site em poucos minutos. A réplica recebe o arquivo pela cópia do state.
- A pessoa precisa ter entrado uma vez em leetify.com com a Steam e com o perfil público, como quem está no `friends.json`.

### Clipes da galera

Além do Allstar, a matilha manda clipe à mão:

- **Na bot:** no privado, arrastar o vídeo (até 20 MB, limite do Telegram para bots) ou colar um link do YouTube, Medal, Twitch e afins. A legenda vira o título. No grupo, responder o vídeo ou o link com `/enviar`. A bot pergunta de quem é a jogada com botões, e quem mandou pode apagar.
- **No site:** `/enviar` abre o formulário só com o link que a bot manda (`/enviar` no privado). O link é assinado, é de quem pediu e vale 2 horas. Aceita vídeo de até 90 MB ou link.
- Só manda quem está num grupo assinado (a bot confere com `getChatMember`), quem se ligou pelo `/eusou` ou quem está em `TELEGRAM_ADMINS`. São no máximo 15 por pessoa a cada 24 horas e 300 no total.
- Os clipes ficam em `DATA_DIR/subs.json` e os vídeos em `DATA_DIR/subs/`. O site entrega em `/m/<id>.mp4`. A chave dos links fica em `DATA_DIR/subs.key`.
- A bot não posta clipe mandado no grupo sozinha. Para mostrar, usa o Encaminhar do site ou o modo inline.

`/clips` passa os clipes com setas (◀ 🎲 ▶) editando o mesmo vídeo, e `/clips nome` mostra os de uma pessoa. `/eusou nick` liga a conta do Telegram ao nick, para a bot marcar a pessoa e os clipes saírem no nome dela; o campo `telegram` do `friends.json` continua valendo.

Modo inline: escrever `@BadNewsFursapp ace` em qualquer chat lista os clipes que batem para mandar ali. Precisa ligar uma vez no BotFather com `/setinline`. O @ antigo, `@aperfeitinhabot`, continua apontando para a mesma bot.

### Clipes gravados pela BNF

O gravador (`clipper/`, à parte do site) roda num PC Linux com GPU e CS2. Ele acha as partidas novas da matilha, baixa a demo da Valve, escolhe os melhores lances, grava no próprio CS2 e manda o vídeo para o site, sem depender do Allstar. O passo a passo da máquina está em [`clipper/README.md`](clipper/README.md).

- **Cadastro na bot:** no privado, `/demos <código de autenticação> <código da última partida>`. Os dois códigos vêm da página de ajuda da Steam para o CS2 ("Códigos de autenticação de histórico de partidas"). A bot apaga a mensagem com os códigos na hora. `/demos` mostra o estado e `/demos parar` apaga o cadastro. Só funciona para quem está na matilha e ligado pelo `/eusou` ou pelo `/matilha`.
- Os códigos ficam em `DATA_DIR/demos.json` (permissão 600, gravação atômica). Não aparecem no site; saem só pela API do gravador.
- **API do gravador:** `/api/clipper/players`, `/advance`, `/broken` e `/clips`, com `Authorization: Bearer $CLIPPER_TOKEN`. Sem `CLIPPER_TOKEN` (ou com menos de 32 caracteres) a API responde 404 e o `/demos` fica desligado. O mesmo token vai no `env` do gravador. Gere com `openssl rand -hex 32`.
- Quando a Steam recusa o código (a pessoa trocou o código de autenticação, ou o código da partida é velho demais), o gravador avisa o site, o `/demos` mostra o motivo e a pessoa cadastra de novo.
- Os clipes entram no mesmo `subs.json` dos clipes da galera, com a marca "gravado pela BNF" e o filtro próprio em `/clips`. Cada lance tem uma chave (partida, pessoa, round e tick), e o site recusa a repetida. Ficam no máximo 240 clipes gravados (quando passa, o mais velho sai), separados dos 300 mandados à mão.

### Mix

- `/mix hoje 22h mirage` abre a lista no grupo. `2x2`, `3x3` ou `4x4` mudam o tamanho do time; sem isso é 5x5. O nome do mapa vira o mapa do mix.
- Qualquer pessoa do grupo entra no ✋ e sai no 🚪. Quem não tem Telegram entra com `/mix add Nome`. Quem não está no `friends.json` entra como convidado, com a mediana da Nota do Grupo no sorteio.
- O 🎲 sorteia os times pela Nota do Grupo: ordena com um pouco de ruído, distribui em serpentina e troca pares enquanto a diferença entre os times cair. Com gente para 3 times sai rei da mesa; com 4, semifinal e final. Quem chegou por último e não cabe fica na reserva. Antes do primeiro placar dá para sortear de novo ou voltar para a lista; depois do sorteio, esses dois botões são só de quem marcou o mix ou de um admin.
- "Equilibrar times" monta os times sem sorte: testa todas as divisões (126 no 5x5, 126 mil no 3x5, 2,6 milhões no 4x4, cortando cedo o que já não ganha) e fica com a menor diferença de média da Nota do Grupo; no empate, a que deixa os melhores de cada lado mais perto. Só no 4x5 (488 milhões de divisões) não dá para testar tudo: parte de 65 começos fixos e refaz cada par de times do melhor jeito até não melhorar, então é a menor que a busca acha. Apertar de novo quando a divisão sairia igual não mexe em nada (nem no veto) e avisa que os times já estão equilibrados. Quem não tem Nota entra com a mediana da matilha. Na lista aberta qualquer um usa; depois, só quem marcou ou um admin. O cartão e o site mostram "Times equilibrados pela Nota do Grupo · diferença de X", e o veto segue igual ao do sorteio.
- "Sugerir horário pro Mix" (no site em `/mix`, no botão do cartão e da ajuda, ou com `/mix horario`) é uma estimativa nossa, não agenda: pega o começo das partidas da matilha nas últimas 8 semanas (fim menos 2 minutos por round, ou 40 minutos sem rounds), no horário de Brasília, com 1 hora de folga para cada lado. A chance de cada um numa hora da semana é a fatia das suas semanas ativas com partida ali (a semana de agora só conta para as horas que já passaram); com 50% ou mais, a pessoa é provável. Convidado e quem jogou em menos de 2 semanas ficam de fora. Saem as três horas dos próximos 7 dias que juntam mais gente (pelo menos 3 horas entre elas), dizendo quantos faltam para o 5x5 e quem já está na lista aberta. No grupo, botão e comando respondem no máximo uma vez a cada 2 minutos. O site mostra sempre a data ("terça (08/12) às 21h"), porque a página fica em cache; no grupo, a resposta sai na hora e usa "hoje" e "amanhã".
- Veto de mapas: em mix de dois times sem mapa (fora do 2x2, que segue com o mapa do comando ou da votação), o veto começa sozinho quando os times saem (sorteio ou fim da escolha dos capitães). O pool tem 9 mapas (Ancient, Anubis, Cache, Dust II, Inferno, Mirage, Nuke, Overpass, Train). Os capitães (o primeiro de cada time) banem um mapa cada, alternando, até sobrar um, que vira o mapa do mix: são 8 bans, 4 de cada. Começa o time de nota média menor, e o último ban é do time de nota maior. Fora da vez, ninguém bane; se o capitão não tem Telegram, alguém do time bane por ele; admin bane pelo capitão ausente, e quem marcou o mix bane por um time em que ninguém tem Telegram; nos dois casos o site mostra "(por Fulano)", e ninguém bane pelo time adversário do próprio. Com mapa no comando (ou votado), não tem veto, mas quem marcou ou um admin pode pedir no "Vetar mapas". Sortear de novo ou voltar para a lista zera o veto e devolve o mapa de antes. Se o placar chega no meio do veto, o veto acaba ali e o mapa fica o da partida no Leetify (ou o de antes do veto). A revanche veta de novo, em vez de herdar o mapa que sobrou. Com 3 ou 4 times não tem veto: o mapa sai do comando ou da votação.
- O placar entra pelo botão do time que ganhou, por `/placar 13 9` (na ordem do jogo) ou sozinho: a cada busca no Leetify, a bot procura uma partida que terminou depois do sorteio com gente dos dois times. ↩️ desfaz o último placar.
- Lobby que passou da data sem placar sai sozinho do `mix.json` (e do site), em `Mix.ExpiresAt`. Vale o mais tarde entre:
  - com horário marcado, 6 horas depois do horário (`mix.LateGrace`, folga para não sumir com mix em andamento); sem horário, 24 horas depois de aberto (`mix.StaleAfter`);
  - com os capitães escolhendo, 6 horas depois da última escolha (`DraftAt`);
  - com os times sorteados, 12 horas depois do sorteio (`mix.ClipWindow`), que é até quando a bot procura o placar no Leetify e um clipe entra no mix.

  Mix com algum jogo anotado ou com clipe ligado foi jogado e não sai; encerrado ou cancelado também não. A cada busca no Leetify a bot troca o cartão no grupo por um aviso de "Mix expirado", sem botões, com quem estava na lista, e só depois tira o lobby do arquivo (conferindo com o arquivo travado, para não apagar um mix que acabou de ganhar placar). São no máximo 5 cartões por ciclo; se o Telegram responder 429 ou a rede falhar, o resto espera o próximo ciclo. Quem venceu há mais de 48 horas (a primeira passada depois do deploy, por exemplo) sai sem editar o cartão. Um clique que chega depois disso recebe "Esse mix expirou." e não mexe no cartão.
- Clipe mandado por quem jogou, até 12 horas depois do sorteio, entra na página do mix. O botão "Não é do mix" tira.
- O cartão do mix é uma mensagem só, editada a cada clique, com cara de lobby: os dois lados em colunas (texto monoespaçado), vagas numeradas, capitão marcado com "(c)", reserva e o veto com os banidos riscados. O site mostra as lobbies em `/mix` e cada mix em `/mix/<id>`: os dois times lado a lado com foto, Nota do Grupo e Premier, as vagas abertas, o placar no meio e o pool do veto com quem baniu cada mapa. Os dados ficam em `DATA_DIR/mix.json`; mix antigo, sem veto, continua valendo.

### Overwatch

A matilha julga demos suspeitas. A demo sobe pelo site e o veredito é votado no Telegram.

- `/overwatch` no privado dá o link do formulário (`/overwatch/enviar`), assinado com o nome da pessoa na matilha, só de quem pediu e válido por 2 horas. Só recebe quem é da matilha (o mesmo critério do `/cheater`: campo `telegram` do `friends.json` ou `/eusou`). No grupo, o comando leva para o privado.
- O formulário pede o suspeito (nick, Steam, ou time e posição) e, opcionais, a partida (link do Leetify, id ou código de compartilhamento), o mapa, onde olhar e uma descrição curta. A demo vai em `.dem` ou compactada (`.zst`, `.bz2`, `.gz`), até `OVERWATCH_MAX_MB`; ZIP não entra, porque não dá para saber pelo começo se dentro tem uma demo. O arquivo é conferido pelos primeiros bytes. O link (`t`) é o primeiro campo do formulário e é conferido antes de ler o resto do corpo. Cada pessoa tem até 2 casos em votação, e o site, até 10; a vaga é reservada antes de a demo começar a subir, então envios em paralelo além do limite voltam sem gravar nada.
- A bot posta o cartão do caso nos grupos assinados (`/assinar`) com os botões **Cheater**, **Na dúvida** e **Limpo**. Vota quem é da matilha, um voto por pessoa; dá para trocar, e o clique repetido não muda nada. Quem abriu o caso não vota. O cartão mostra a contagem. O cartão de cada grupo é guardado assim que sai; grupo em que o envio falhou ganha o cartão na volta seguinte.
- A demo traz SteamID, nome e chat dos dez jogadores, então não tem link público. O botão **Link da demo no privado** do cartão (e o `/overwatch` no privado, que lista os casos abertos) manda a quem é da matilha um link pessoal, só daquele caso, válido por 2 horas (`/overwatch/<id>/demo?t=...`). Quem nunca abriu o privado da bot recebe o aviso para abrir antes. Sem link, com link vencido ou de outro caso, o download dá 403.
- Em 7 dias o caso fecha pela maioria simples; empate ou nenhum voto fecha sem veredito. A demo é apagada do disco, a bot troca o cartão pelo resultado e responde nele com o veredito. Quem fecha é a líder, a cada 15 s; se ela estiver fora no prazo, fecha quando voltar.
- O site mostra os casos em `/overwatch` e cada um em `/overwatch/<id>`; a página do caso diz para pedir o link da demo no bot. Os casos ficam em `DATA_DIR/overwatch.json` (gravação com trava e `fsync`; se o arquivo ficar ilegível, a escrita é recusada e cada estrago diferente é copiado para `overwatch.json.bak-<data>`) e as demos em `DATA_DIR/overwatch/`.
- As demos não vão para a réplica (`deploy/bnf-replica.sh` exclui `overwatch/`); lá a lista e o resultado aparecem, mas o download e o envio esperam a líder.
- O padrão de `OVERWATCH_MAX_MB` é 95, para caber nos 100 MB que a Cloudflare Free e Pro deixam passar num envio; demo maior vai compactada. Subir o valor só adianta se o proxy e a CDN aceitarem o corpo maior.
- A página pública mostra quem enviou pelo nome na matilha (`friends.json` ou `/eusou`), nunca o @ do Telegram; sem nome, "um membro da matilha". O id do Telegram fica só no `overwatch.json`.

### Discord

A mesma bot roda num servidor do Discord, junto com a do Telegram, na instância líder.

- **Comandos com /:** `/menu`, `/clips`, `/clip`, `/top`, `/rank`, `/jogador`, `/partidas`, `/mapas`, `/dupla`, `/fato`, `/fila`, `/eusou` e `/ajuda`. Eles respondem com os mesmos textos do Telegram, convertidos para o Markdown do Discord, e os botões navegam do mesmo jeito. Ficam registrados em cada servidor em que a bot entra, então aparecem na hora. A resposta vem "pensando" e é trocada pela de verdade, para dar tempo ao vídeo.
- **`/canal`** (só para quem pode gerenciar o servidor) escolhe o canal que recebe os clipes gravados pela BNF, a jogada da partida, o MVP da matilha, o clip da semana, o mix, os casos do Overwatch e os avisos do grupo. **`/assinar`** e **`/parar`** ligam e desligam os avisos em outros canais (`discord.subs`).
- **Vídeo:** só o arquivo anexado vira player no Discord, e o anexo de bot tem o limite do servidor (10 MB sem impulso, 50 MB no nível 2, 100 MB no 3). O vídeo que já cabe vai como está; o resto ganha uma cópia que cabe, feita pelo ffmpeg do contêiner (720p60 num clipe de 17 s em 10 MB) e guardada em `DATA_DIR/discord-videos` por um mês sem uso. Ao conectar, a bot já deixa prontas as cópias dos últimos 10 clipes do gravador. Se a cópia falhar, vai o link de `/clipe/<id>`.
- **Cartão do clipe:** o clipe do gravador sai no jeito do Discord, com o vídeo anexado, quem fez (nome, foto e link da ficha), o lance como título clicável, a jogada e o MVP, o mapa, a data e os botões da ficha e de mais clipes. Os botões de navegação num post do canal abrem uma resposta só para quem clicou, sem mexer no post.
- **Estreia:** com canal escolhido, a bot manda uma vez por versão (`discord.backfill_v`) as boas-vindas com o menu, os últimos 5 clipes do gravador e o clip da semana.
- **Quem é quem:** `/eusou` liga o id do Discord ao steam64 (`discord.links`). Dentro da bot, quem age pelo Discord vira um usuário de id negativo (`-snowflake`), então o mix, o cheater, o Overwatch e os códigos usam a mesma lógica do Telegram. Esse id nunca chega ao Telegram: a camada da API recusa (`errDiscordUser`).
- **Mix:** é um lobby só. `/mix hoje 22h mirage` no Discord abre o mix do grupo do Telegram (o da Central do Abalo), e o mix aberto no Telegram aparece no canal. O cartão fica igual nos dois e se atualiza nos dois a cada clique; quem entra por qualquer lado cai na mesma lista. `/placar 13 9` e os botões (sortear, equilibrar, capitães, veto, placar, MVP, revanche) funcionam lá; o Sugerir horário fica só no Telegram por enquanto.
- **`/enviar`** aceita o vídeo anexado (até 90 MB) ou o link, com título. **`/configurar`** mostra o passo a passo e abre um formulário privado para os dois códigos da Steam; o clipe automático sai no canal. **`/gravar CSGO-...`** pede o clipe de uma partida. **`/lances`** abre os lances das últimas partidas (igual ao Telegram, ver o README do gravador): o pedido entra na fila, a barra fica no canal e o vídeo sai lá.
- **`/overwatch`** dá o link pessoal do formulário da demo; os casos saem no canal com os botões de voto e o link da demo só para quem clicou. **`/cheater`** lista as partidas fora da conta, com os botões para desmarcar, ou pede a confirmação de uma partida (id ou link).
- **Para ligar:** crie o app em discord.com/developers, gere o token na aba Bot e convide com os escopos `bot` e `applications.commands` (permissões: enviar mensagens, inserir links, anexar arquivos e usar comandos). Ponha o token em `DATA_DIR/discord.token`, com permissão 0600. A bot liga em até 1 min, sem reiniciar. Ela não precisa de intent privilegiada: só usa a de servidores.

## Partidas com cheater

Marcar cheater não passa por formulário no site. Cada partida do histórico (perfil e feed da home) tem o botão **Tinha cheater?**, que abre a Perfeitinha com `?start=cheat_<id da partida>`. O botão só aparece com `TELEGRAM_BOT_TOKEN` e `TELEGRAM_BOT_USERNAME` preenchidos. Passo a passo:

1. A bot só responde no privado e só a quem está em `data/friends.json` com o campo `telegram` (o @, sem diferenciar maiúsculas, ou o id numérico) ou a quem se ligou a um nick da matilha pelo `/eusou` (convidado não conta). O Telegram é quem diz quem clicou; o link não carrega permissão nenhuma. Prefira o **id numérico** do Telegram no `friends.json`: o @ pode ser trocado ou passar para outra pessoa, e o id não. O botão não aparece em partidas só de convidados (gente que joga com o Zuza e não está na lista).
2. Ela mostra a partida (mapa, data, placar) e pergunta com botões **Marcar** ou **Cancelar**. Uma partida já marcada pergunta **Desmarcar** ou **Cancelar**. O id precisa ter o formato de id de partida e existir no histórico; há limite de 10 marcações a cada 10 minutos por pessoa.
3. Ao confirmar, a marca (id, quem marcou, quando) vai para `DATA_DIR/cheaters.json`, fora do cache de 8 horas do Leetify, e o site é montado de novo na hora. A segunda instância do deploy percebe o arquivo em poucos segundos.
4. A partida marcada sai de `Player.Matches` e de `recent_matches` de todo mundo que jogou nela, então K/D, forma, sequência, mapas, duplas, aces, feed e a Nota do Grupo são recalculados sem ela. Ela aparece no perfil em "Fora da conta", com o botão **Desmarcar**.
5. `/cheater` (no privado) lista as partidas fora da conta, marcadas ou pegas pela detecção automática, com botão para desmarcar ou liberar. As métricas agregadas do Leetify (Leetify Rating, Premier, Aim, Utility...) vêm prontas da API e não dá para tirar uma partida delas; a página avisa isso.

### Detecção automática

A partida sai da conta sozinha quando alguém **do time adversário da matilha** tem, nela, **Preaim** de 3,5° ou menos ou **Time to Damage** de 350 ms ou menos (só para quem jogou pelo menos 10 rounds da partida, `CheatMinRounds`: em partida curta, ou para quem saiu cedo, poucos duelos dão números baixos sem cheat), ou tem **Aim** de 97 ou mais na nota do perfil no Leetify (`internal/stats/cheater.go`). Da matilha é quem está em `data/friends.json`: essa pessoa nunca é apontada, nem com esses números. Quem jogou do lado da matilha também não, convidado (quem joga com o Zuza e não está na lista) incluído. Mix, com gente da matilha nos dois times (a mesma conta da bot para achar o jogo do mix), não tem detecção. A regra de quem passa é `store.CheatPool`. Valor zero, ausente ou NaN é falta de dado e não conta.

- Os números vêm da partida completa (`/v2/matches/<id>`, `stats[].preaim` em graus e `stats[].reaction_time` em segundos), que o refresh já busca uma vez para cada partida nova de quem está na lista e guarda no cache (`Snapshot.Boards`). A detecção não faz chamada nenhuma a mais: é refeita a cada montagem do site a partir do que está guardado, sem gravar nada no `cheaters.json`.
- A nota de Aim não vem na partida: é o `rating.aim` do `/v3/profile` de cada adversário da matilha que não está na lista, lido numa chave só por `store.fillAim`. Só entram partidas que terminaram há menos de 24 horas, cada steam64 é lido uma vez (`Snapshot.OppAim`, que vence em 8 horas como todo dado do Leetify) e são no máximo 10 perfis por ciclo, depois de amigos e partidas completas; o resto fica para o ciclo seguinte. No board fica só o resultado da regra (`BoardPlayer.AimFlag`), sem o número, então a partida não volta para a conta quando o cache por steam64 vence; a etiqueta passa de "Aim 98" para "Aim ≥ 97". Perfil privado ou sem conta fica sem marca e não marca. Se a nota chega depois do aviso, a partida sai da conta quando ela chegar.
- Custo: por partida nova, até 1 chamada por adversário (5 numa partida 5x5; mix não gasta nenhuma); por ciclo, no máximo 10 a mais, cerca de 3 segundos com o intervalo de 300 ms entre chamadas.
- O efeito é o da marca manual: a partida vai para "Fora da conta" no perfil ("Detectado automaticamente: Preaim 3.1° de Fulano") e não mexe na Nota do Grupo.
- O aviso da partida no grupo, quando a detecção automática pegou alguém, é só o nome de todos os pegos e a frase "Essa partida não valeu, bora de novo!" (`cheaterNotice`): sem placar, mapa, destaques, número, foto, vídeo nem botões. Partida marcada à mão antes do aviso tem o mesmo aviso curto; como a marca não diz quem era o cheater, sai só a frase. Para não sair limpo antes da detecção, o aviso espera a partida completa e a leitura do perfil de todo mundo de fora da lista, até 30 minutos depois do fim da partida (`partyHold`). Passado isso, sai do jeito que estiver; se a detecção pegar depois, a partida sai da conta, mas o aviso não é refeito.
- Na página `/partida/<id>`, quem foi pego aparece com o nome riscado, a etiqueta "cheater" e o número irregular em vermelho; pela regra de Aim, a linha ganha a etiqueta "Aim 98 (perfil)" (ou "Aim ≥ 97 (perfil)" depois que o número venceu). Em "Quem carregou" quem foi pego não é elogiado (numa partida marcada à mão, quem não é da matilha também não): vale o próximo melhor do time, e o bloco some se não sobrar ninguém.
- Para desfazer, alguém da matilha abre a partida na bot (link **Não era cheater?** em "Fora da conta" ou `/cheater`) e toca em **Liberar**. A liberação vai para o `cheaters.json` (`"cleared": true`, com quem liberou), a partida volta para a conta e a detecção não a tira mais. Marcar a partida à mão depois troca a liberação pela marca.

## Licença

AGPL-3.0, como o projeto original. Os dados são do [Leetify](https://leetify.com/), e os ícones de mapa e de patente são da Valve.
