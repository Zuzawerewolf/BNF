# Gravador de clipes da BNF

Roda num PC Linux com GPU NVIDIA e CS2 instalado. Faz sozinho o que o Allstar fazia:

1. **Partida nova.** A cada 2 minutos pergunta ao site quem cadastrou os códigos com `/demos`. Depois pergunta à Steam (`GetNextMatchSharingCode`) se essa pessoa jogou partida nova.
2. **Link da demo.** Troca o código da partida pelo link da demo no Game Coordinator do CS2 (`gc/resolve.js`, com `steam-user` e `globaloffensive`), logado numa conta própria do gravador.
3. **Download.** Baixa o `.dem.bz2` do servidor de replay da Valve. Logo depois da partida a Valve leva alguns minutos para pôr a demo no ar; o gravador insiste por até 40 minutos.
4. **Lances.** Lê a demo com o [demoinfocs-golang](https://github.com/markus-wa/demoinfocs-golang) e escolhe os lances da matilha pela mesma conta fixa e explicável da Nota do Grupo (`internal/highlight`): multikill, clutch, wallbang, noscope, pela smoke, cego, no ar, faca. São no máximo 4 por partida e 2 por pessoa. Veja "Lances" abaixo.
5. **Gravação.** Abre a demo no CS2 de verdade e, para cada lance:
   - pula para o começo (`demo_gototick`);
   - segue a pessoa (`spec_player "nome na demo"`);
   - liga o gravador de tela (gpu-screen-recorder, com NVENC);
   - solta a demo seguindo o roteiro de câmera (`internal/director`).
6. **Envio.** Corta e comprime com o ffmpeg (H.264, faststart, fade de 0,25 s) e manda para `/api/clipper/clips`. No site o clipe aparece com a marca "gravado pela BNF".

## Lances

Cada kill vale 1 ponto, e os detalhes somam: HS, wallbang, noscope, pela smoke, cego, no ar e faca. Também somam:

- **flick:** a mira girou 30° ou mais nos 0,25 s antes da kill;
- **de longe:** 1800 unidades ou mais;
- **entry:** a primeira kill do round;
- **no sufoco:** quem matou estava com 20 de vida ou menos;
- **rajada:** 3 kills ou mais em até 4 s.

Kill em quem estava de eco (menos de 1000 de equipamento, fora dos pistol rounds) perde meio ponto. Multikill e clutch ganham bônus. O lance vira clipe com 5 pontos ou mais.

Não há guia oficial do que é um bom clipe. O Leetify usa uma nota de destaque por pessoa e não publica a conta. Os guias de fragmovie concordam em três coisas, que é o que o gravador faz:

1. **Cortar o tempo morto.** Kills a mais de 5 s uma da outra (`moments.gap`; 0 desliga) viram trechos separados, emendados no vídeo, que terminam 2 s depois da kill. O lance tem no máximo 30 s.
   - Cada trecho começa na troca de tiro: 1 s antes do primeiro tiro dado nos 3 s antes da kill (`moments.lead`), e nunca menos que 1,5 s antes da kill (`moments.min_pre`). Sem tiro (faca), começa 3 s antes. Assim o one tap não arrasta 3 s de corrida, e o spray aparece inteiro.
   - O primeiro trecho ganha 1,5 s a mais (`moments.intro`) para mostrar a mira chegando no lance.
2. **Rolar direto, como no Allstar.** Sem câmera lenta: ela partia o trecho em tomadas, e a emenda pulava da última kill direto para o hino já tocando. Depois da última kill o lance segue mais 1,5 s (`moments.outro`, 3,5 s no total), abre do preto e fecha escurecendo com o som baixando, em vez de cortar seco.
3. **Hino do MVP.** Se quem fez o lance foi o MVP do round, tem música própria (kit de música) e o lance fechou o round, o clipe segue 6 s depois do fim do round (`moments.anthem`; 0 desliga) com a música tocando. A demo do CS2 não traz o evento de MVP: o gravador vê o contador de MVPs de cada um subir e lê o kit de música (`m_iMusicKitID`).
5. **Jogada da partida e MVP da matilha**, como nas transmissões. Em cada partida, o lance de maior nota é a jogada da partida. O MVP da matilha é quem da matilha mais matou (empate: quem morreu menos, depois mais tiro na cabeça), e o melhor lance dele vai com a linha do card: K-D, % de HS, rounds de 3K+, clutches e MVPs de round. O site guarda as marcas (`feature`, `stats`), e a bot posta esses clipes na Central do Abalo, marcados como beta. Enquanto o gravador está em teste, todo clipe também vai para o privado dos admins, para conferir.
4. **A tela de quem jogou.** O clipe inteiro é na primeira pessoa, com a mira, como nos replays das transmissões. A terceira pessoa só aparece em volta das kills de granada e de faca.

## Marca da BNF

Todo clipe abre com a arte da BNF (logo, nome e lema, `internal/movie/brand/card.png`) no lugar do preto, que some por cima do jogo em menos de um segundo. Assim o primeiro quadro, que vira a capa no Telegram e no Discord, é o logo. Dentro do lance não vai marca. Para tirar: `"no_brand": true` em `record.movie`.

## Lances das partidas (pedido pela bot)

O automático grava só os melhores (até 4 por partida). Depois de ler a demo, o gravador também manda ao site o **catálogo** da partida (`POST /api/clipper/catalog`, `highlight.Catalog`): todo lance da matilha com nota 2,5 ou mais (um 2K seco, ou uma kill só com wallbang, noscope, faca ou cego) e os **vacilos**:

- **bang em aliado:** flash da pessoa que cegou alguém do próprio time por 2,5 s ou mais. Vira um lance só por flash, gravado na tela de quem ficou cego (`Moment.Follow`). Quem se cegou com a própria flash por 3 s ou mais também entra.
- **kill em aliado** e **morte pela própria granada** (ou sozinho).

Na bot, **`/lances`** (ou o botão no menu e no `/partidas`) lista as últimas partidas com o mapa, o modo e o placar do Leetify (a partida é casada pelo mapa, pela hora e por quem jogou). Dentro da partida, os lances vêm do maior para o menor, com filtros (3K+, Clutch, Especiais, Vacilos). Qualquer um da matilha pede qualquer lance:

- já gravado (✅): o vídeo chega na hora;
- senão, entra na fila (`DATA_DIR/renders.json`), na frente das partidas automáticas. O gravador pergunta ao site a cada 20 s se tem pedido, grava só aquele lance e manda com `request: true`. O clipe vai para o site, mas não sai no privado de ninguém nem na Central: vai para o chat de quem pediu.

A mensagem do pedido vira uma **barra de progresso** que a bot edita a cada 4 s: posição na fila e tempo, depois a etapa (baixando, lendo, abrindo no CS2, gravando, mandando pro site) com a porcentagem. O gravador manda a etapa no quadro (`job` no `/api/clipper/status`); na gravação a barra anda pelo tempo médio de um lance pedido (`render_secs`, uns 5 min antes de medir). A página **`/lances`** do site mostra os mesmos lances e a mesma barra, ao vivo (`/api/lances`).

As demos ficam no disco do gravador (as 20 mais novas, `KeepDemos`); se a pedida já saiu, ele baixa de novo pelo código. Se a Valve já apagou a demo, ou o lance não está nela, o pedido fecha com o motivo (`/api/clipper/render-failed`).

**Backlog:** com a máquina livre, sem partida na fila e sem pedido, o gravador vai gravando de antemão os lances das demos que estão no disco (da partida mais nova para a mais velha, do lance de maior nota para o menor) e guarda em `prontos/` na pasta de trabalho, sem mandar ao site. Quando alguém pede um deles, ele só sobe o arquivo e o vídeo chega em segundos. Ele grava um lance por vez e olha a fila e os pedidos entre um e outro, então partida nova e pedido nunca esperam mais que um lance. Cada lance tem uns 40 MB (1080p60). O teto é `backlog.max_gb` (padrão 15 GB; negativo desliga), e ele para se o disco ficar com menos de `backlog.min_free_gb` livre (padrão 20 GB). Quando a pasta enche, saem os lances de demos que já foram apagadas do disco.

Para ver o catálogo de uma demo sem abrir o jogo:

```sh
bnf-clipper demo -config ~/.config/bnf-clipper/config.json -catalogo partida.dem
```

## Cadastro, fila e pedidos (bot)

- **`/configurar`** no privado da bot pede os dois códigos, um de cada vez, e apaga as mensagens. Os códigos ficam em `DATA_DIR/demos.json` (0600), no perfil da pessoa. A partida do código cadastrado já entra na fila, então quem cadastra logo depois de jogar recebe o clipe dessa partida.
- **`/fila`** mostra as partidas da pessoa na fila, com a posição e o tempo estimado, as últimas feitas e os últimos clipes. O gravador manda o quadro (`POST /api/clipper/status`) a cada volta e antes e depois de cada partida. O quadro tem a fila, as 40 últimas feitas e a média por partida (média móvel do tempo de baixar, gravar e mandar; 6 min até medir). Se o gravador ficar 15 min sem mandar, a bot avisa.
- **`/gravar CSGO-…`** pede uma partida antiga pelo código (até 5 esperando por pessoa). Colar um código de partida no privado, com o automático ligado, faz o mesmo. Os pedidos vão em `requests` no `GET /api/clipper/players`, e o site tira cada um da lista quando ele aparece no quadro.
- Quando o clipe sobe, a bot manda o vídeo no privado de quem fez o lance.

## Câmera (sem HLAE)

O HLAE só existe no Windows, mas o CS2 roda nativo no Linux e tem o que precisamos no console:

- `pov`: o clipe inteiro na visão da pessoa, com a tela limpa: `cl_draw_only_deathnotices 1` deixa só o killfeed e a mira.
- `cine` (padrão):
  - Abre com 2,5 s de câmera livre fazendo meia volta em torno da pessoa, aproximando e olhando para a cabeça dela. São 32 `spec_goto` por segundo, com a posição suavizada (Catmull-Rom) a partir da trilha que o parse guardou.
  - Corta para o POV antes da primeira kill.
  - Põe a última kill em câmera lenta (`demo_timescale 0.4` por 0,8 s de jogo).

Veja o roteiro sem abrir o jogo:

```sh
bnf-clipper demo -config ~/.config/bnf-clipper/config.json --script partida.dem
```

Os comandos de câmera ficam em `commands` na configuração, porque mudam entre versões do CS2. O CS2 de dezembro de 2026 não tem mais `spec_player_by_accountid`: o padrão é `spec_player "{name}"`, com o nome da pessoa dentro da demo. Um nome com aspas, `;` ou caractere de controle não vai para o console, porque emendaria outro comando. Nesse caso a câmera não troca de alvo. No CS2, `spec_mode 2` é primeira pessoa e `spec_mode 4` é a câmera livre, diferente do CS:GO. Depois de um `demo_gototick`, o jogo esquece o `spec_player`, então o gravador espera o pulo terminar (`SeekWait`, 2,5 s) e só então aponta a câmera. Quem já resolveu isso antes: [grvig/auto-highlights](https://github.com/grvig/auto-highlights) (`highlights/recorder/cs2_commands.py`).

## Console do jogo

Há três jeitos, escolhidos em `cs2.console`:

- `netcon` (padrão, o que funciona no Linux): o CS2 aberto com `-netconport 29001` aceita comandos em texto, um por linha, na porta TCP 29001 (`cs2.netcon`).
- `vconsole`: o canal do VConsole2, na porta 29000. Só executa comandos com o CS2 aberto com `-tools`, e o `-tools` **não abre no Linux**, porque falta a `libmodtools.so`. O jogo mostra "arquivo ausente ou corrompido" e para no logo da Valve. Sem `-tools`, a porta abre, mas recusa os comandos ("No Message Handler Claimed Ownership").
- `keybind`: o gravador escreve os comandos em `cfg/bnf_cmd.cfg` e aperta F13 com o `xdotool`. O `bnf_clipper.cfg` liga F13 a `exec bnf_cmd`. Cada envio leva uns 120 ms, então serve bem para o estilo `pov`. No `cine` a câmera livre fica travada.

A porta do netcon não tem senha. Ela só fica aberta enquanto o CS2 do gravador está aberto, mas é bom bloquear a 29001 no firewall para quem vem de fora da máquina.

Para abrir o CS2 sem passar pela janela "Processando sombreadores da Vulkan" da Steam, use em `cs2.launch` o runtime da Steam direto. A Steam continua aberta e logada:

```json
"launch": ["env", "SteamAppId=730", "SteamGameId=730",
  "/home/gravador/.steam/steam/steamapps/common/SteamLinuxRuntime_sniper/_v2-entry-point", "--verb=waitforexitandrun", "--",
  "/home/gravador/.steam/steam/steamapps/common/Counter-Strike Global Offensive/game/cs2.sh",
  "-steam", "-insecure", "-novid", "-fullscreen", "-width", "1920", "-height", "1080", "-netconport", "29001", "+exec", "bnf_clipper"]
```

Cada lance gravado passa por uma conferência. Se o vídeo ficar 60% ou mais parado (aviso de erro, tela preta ou loading), ele não vai para o site, e o gravador salva um print da tela em `work/debug`. Também fica salvo um print de como a tela estava logo depois de carregar a demo (`debug/demo-carregada.jpg`).

## Quadro a quadro (`record.mode: "movie"`)

Em vez de capturar a tela em tempo real, o CS2 renderiza e salva cada quadro, e o vídeo sai liso, com o som certo e sem nada do que estiver por cima da janela. O caminho é o plugin do [CS Demo Manager](https://github.com/akiver/cs-demo-manager) (licença MIT), que o [cs2-highlight-maker](https://github.com/Ary-x86/cs2-highlight-maker) já usa no Linux:

1. O gravador copia o `libserver.so` do plugin para `game/csgo/csdm/bin/linuxsteamrt64/` e põe `Game csgo/csdm` antes de `Game csgo` no `gameinfo.gi`. O jogo carrega o plugin no lugar do próprio `libserver.so`, e o plugin repassa tudo para o original. O plugin volta o `gameinfo.gi` do backup assim que carrega, e o gravador apaga a pasta `csdm` no fim.
2. Ao lado da demo vai um `<demo>.json` com ações por tick. Para cada lance:
   - pula para 1 s antes do lance e trava o `host_framerate`;
   - pausa uns ticks antes do começo;
   - `spec_mode 1` e `spec_player <EntityID da pessoa>`;
   - `startmovie <nome> jpg wav` no começo e `endmovie` no fim.

   O último lance termina com `quit`.
3. O CS2 abre com `-insecure` e `+playdemo`. Todos os lances da demo saem numa sessão só. Os quadros caem em `work/movie/frames`, e o ffmpeg junta cada lance num mp4 com NVENC.

Para instalar o plugin, baixe o `static/cs2/libserver.so` de uma versão do CS Demo Manager para `work/csdm/libserver.so` (ou aponte `record.movie.plugin`):

```bash
gh api -H "Accept: application/vnd.github.raw" "repos/akiver/cs-demo-manager/contents/static/cs2/libserver.so?ref=v3.21.1" > ~/.local/share/bnf-clipper/csdm/libserver.so
```

Um update do CS2 pode quebrar o plugin. O gravador avisa quando o `csdm.log` não mostra "Hooked FrameStageNotify" em 4 min. Aí é só baixar o `libserver.so` de uma versão mais nova do CS Demo Manager.

Cada trecho vira uma tomada, e cada tomada é uma sequência do plugin e um vídeo; o lance é a emenda delas. Com `record.movie.style: "cine"` (o padrão):

- **Tela de quem jogou:** tudo em primeira pessoa (`spec_mode 1`), com a mira, do começo ao fim, inclusive no hino do MVP.
- **Granada e faca:** de 0,75 s antes a 0,75 s depois da kill (HE, molotov, incendiária ou faca), a câmera vai para a terceira pessoa (`spec_mode 3`), para ver a explosão, o fogo ou a facada, e volta para a tela da pessoa. A câmera livre girando em volta, como no `internal/director`, foi testada e ficava atrás de parede no Anubis. A terceira pessoa do jogo desvia das paredes sozinha.
- **Emendas:** o lance abre do preto (0,3 s) e fecha escurecendo (1,2 s), com o som junto; entre os trechos o som ganha uma rampa de 30 ms para não estalar.

Com `"pov"` é só a primeira pessoa. O vídeo sai em 1920x1080 (16:9), 120 fps.

Com MSAA ligado, o `startmovie` troca vermelho e azul no Linux. `record.movie.swap_rb: true` destroca no ffmpeg; o outro jeito é usar CMAA2 no lugar do MSAA nas configurações de vídeo do CS2.

## HUD de campeonato

Com `record.movie.hud.dir`, os clipes do quadro a quadro saem com a HUD do [cs-hud](https://github.com/drweissbrot/cs-hud) (licença ISC) por cima: placar, relógio, radar, as duas listas de jogadores e quem está sendo seguido. O killfeed é o do próprio CS2.

1. Enquanto o CS2 grava, ele manda o estado do jogo (GSI) para o gravador, em `127.0.0.1:31982` (`record.movie.hud.listen`). Cada post é marcado com o último quadro que o jogo salvou.
2. Depois, cada quadro fica com o estado dele. O estado troca no máximo 10 vezes por segundo (`every`: padrão 12 quadros a 120 fps).
3. O gravador sobe o cs-hud em `127.0.0.1:31983`. O `hud/render.mjs` (Puppeteer) posta cada estado e tira um print transparente em 1920x1080.
4. O ffmpeg sobrepõe os prints em cada tomada.

O tema da BNF (`hud/theme`) tira a caixa de vivos, que cobria o killfeed (o placar já está na barra de cima), e desliga as transições, para cada print sair com o estado já aplicado. Se alguma coisa falhar, o clipe sai sem HUD e o log diz o motivo.

Instalação, com `~/.local/share/bnf-clipper/hud` como exemplo:

```bash
cd ~/.local/share/bnf-clipper/hud
git clone https://github.com/drweissbrot/cs-hud && (cd cs-hud && npm install --omit=dev --ignore-scripts)
cp -r ~/BNF/clipper/hud/theme/. cs-hud/src/themes/userspace/
mkdir -p render && cp ~/BNF/clipper/hud/render.mjs ~/BNF/clipper/hud/package.json render/ && (cd render && npm install)
cp ~/BNF/clipper/deploy/gamestate_integration_bnf.cfg "<pasta do jogo>/game/csgo/cfg/"
```

No Node 20 o cs-hud calcula errado a pasta dele (`paths.js` junta `/../../..` na URL sem normalizar, e aí não acha os temas). Até sair a correção, troque as duas linhas:

```bash
sed -i "s|import { dirname } from 'path'|import { dirname, resolve } from 'path'|; s|dirname(fileURLToPath(import.meta.url + '/../../..'))|dirname(resolve(fileURLToPath(import.meta.url), '../../..'))|g" cs-hud/src/server/helpers/paths.js
```

Na config: `"hud": {"dir": "/home/gravador/.local/share/bnf-clipper/hud/cs-hud"}` dentro de `record.movie`. O `render.mjs` é procurado em `render/` ao lado do `dir` (ou em `script`). O Chrome do Puppeteer precisa do sandbox dele, que usa user namespaces: rode o gravador fora de contêiner que os bloqueie.

### Tamanho e camadas

- A HUD sai menor que a de transmissão: o tema da BNF baixa o `--base-scale-factor` do fennec para uns 7 px e estreita a barra de cima, o painel de quem está sendo visto e o radar.
- Na primeira pessoa, com a arma na tela, só a faixa de cima da HUD aparece (placar e radar: os `top` pixels de cima, padrão 330). A HUD inteira fica para a terceira pessoa (granada e faca). Os trechos saem das trocas de câmera de cada tomada e viram o `enable` do overlay no ffmpeg. Com `top: -1`, a HUD aparece inteira sempre.
- O vídeo sai sempre em 1920x1080 (16:9, pixel quadrado). Se o jogo estiver em outra resolução, a imagem é ajustada sem esticar, com borda preta se precisar.

## Máquina

- **Usuário e tela.** Linux com X11 (Xorg) e o driver da NVIDIA. Crie um usuário `gravador` com login automático numa sessão gráfica leve, como Openbox ou XFCE. A Steam e o CS2 rodam nessa sessão.
- **Sem monitor.** Use um plug HDMI falso de 1080p, que é o jeito mais confiável, ou a tela virtual de `deploy/xorg-nvidia-headless.conf`.
- **Pacotes.**
  - `steam`
  - `ffmpeg`
  - `nodejs` 18 ou mais novo, com `npm`
  - `golang` 1.26
  - [`gpu-screen-recorder`](https://git.dec05eba.com/gpu-screen-recorder/about/)
  - `wmctrl`, que põe o CS2 em tela cheia por cima do painel da área de trabalho
  - `xdotool`, só para o modo `keybind`
  - `procps`, que traz o `pgrep`
- **Duas contas Steam, nenhuma delas a sua.** As contas novas são grátis, e o CS2 também.
  - Uma fica logada no cliente Steam e abre o CS2 para tocar as demos.
  - A outra é a do Game Coordinator (`gc/login.js`).
  - Não dá para ser a mesma: a Steam derruba uma sessão quando a outra entra.
  - Se a conta do GC for limitada (nunca gastou US$ 5), o GC pode não responder. Nesse caso use uma conta não limitada.
- **Chave da Steam Web API.** Pode ser a mesma `STEAM_API_KEY` do site.
- **Token do site.** O `CLIPPER_TOKEN` é o mesmo valor configurado no site.

## Máquina compartilhada

Se o PC também serve para jogar (Sunshine, Steam) ou para mostrar outra coisa na tela, o gravador pode esperar a máquina ficar livre:

```json
"busy": ["/home/gravador/BNF/clipper/deploy/ocupado.sh"],
"cs2": { "close": true, ... }
```

- `busy` é um comando que sai 0 (com o motivo na saída) quando a máquina está em uso e 1 quando está livre. Erro ou demora de mais de 30 s contam como em uso.
- O gravador pergunta antes de cada partida, antes de abrir o jogo e entre um lance e outro. Em uso, as partidas continuam entrando na fila e esperam, sem gastar tentativa. A descoberta de partidas novas não para.
- Demo que não chega em 10 min (a Valve às vezes demora para soltar) volta para a fila: as outras partidas passam na frente e ela tenta de novo a cada 10 min, sem gastar tentativa. Com 3 h na fila sem a demo sair, o gravador desiste dela.
- O CS2 às vezes recebe os dados da partida (o `.dem.info` em `csgo/replays`) e nunca baixa a demo, que já está no servidor de replay da Valve. Passado 1 min do `.dem.info`, ou logo de cara se ele já estava lá de outra vez, o gravador baixa direto de `replay<servidor>.valve.net/730/<resultado>_<token>.dem.bz2` (tudo no nome do `.dem.info`) e descompacta.
- `cs2.close` fecha o CS2 quando o gravador larga a tela (fila vazia ou máquina em uso). Só fecha o jogo que ele mesmo abriu.
- `deploy/ocupado.sh` considera em uso quando o Sunshine tem cliente conectado, quando há um jogo da Steam aberto que não é o CS2 ou quando alguém mexeu no teclado ou mouse há menos de `BNF_IDLE_MIN` minutos (padrão 10). O CS2, como todo jogo com SDL, zera esse tempo enquanto está aberto. Por isso o gravador passa em `BNF_CS2_FECHADO` a hora em que fechou o jogo, e uma "mexida" até 1 min depois disso não conta.
- Se o lance começar e alguém conectar no Sunshine, a pessoa vê o CS2 até o fim daquele lance, que leva uns 30 s.

### CS2 aberto de fundo (`cs2.resident`)

```json
"cs2": { "resident": true, "account": "<steam64 da conta do CS2>", "launch": [..., "-windowed", "-noborder", ...] }
```

- O jogo fica aberto o tempo todo, com o plugin carregado, e cada partida só faz `playdemo` nele. Não abre e fecha o CS2 a cada partida, e a demo também é pedida nele (`csgo_download_match`).
- A janela vai para trás de todas (`wmctrl ... below`), e a janela do Frigate (`cs2.front`, padrão "Frigate", pelo nome) vai para a frente com o foco. Por isso o `launch` usa `-windowed -noborder` em vez de `-fullscreen`.
- Com o CS2 aberto, o Chromium do Frigate às vezes para de desenhar e a tela fica no último quadro do jogo (a logo da Valve). Com `cs2.front_fix`, o gravador olha a tela a cada 15 s: duas fotos iguais com 2 s de intervalo (as câmeras têm relógio) duas vezes seguidas, e ele roda o comando, no máximo uma vez a cada 5 min. `deploy/reabrir-frente.sh` fecha o Chromium do Frigate e abre de novo pelo `frigate-ao-vivo.sh`, via `systemd-run`, fora do serviço do gravador. Só olha com o Frigate (`cs2.front`) como janela ativa: o Grafana do atalho da tela fica parado de propósito. E quando o CS2 abre, uma janela em tela cheia que estava na frente (o Grafana) continua na frente, no lugar do Frigate. O `frigate-ao-vivo.sh` tem que procurar a janela do Frigate pelo perfil (`chromium-frigate`), não pela classe `Chromium-browser`, que o Grafana também tem.
- Esperando, o jogo roda a 20 quadros por segundo e dorme sem foco. Gravando, roda a 90 quadros por segundo de verdade e sem dormir, para o Frigate e o stream do Sunshine não perderem fps. O vídeo não muda, porque é quadro a quadro: 90 por segundo só define quanto tempo leva.
- O roteiro da demo termina com um eco (`bnf_fim_da_demo`) em vez de `quit`.
- Com ele, o `ocupado.sh` recebe `BNF_FUNDO=1`. O Sunshine conectado (a área de trabalho) e alguém mexendo no PC deixam de segurar a gravação. Continuam segurando:
  - um jogo da Steam aberto;
  - a conta do CS2 (`cs2.account`) já estar no CS2 em outro PC, pela Web API da Steam. Abrir aqui derrubaria a partida da pessoa.
- A cada 15 s o gravador confere a máquina. Em uso, fecha o CS2 na hora, mesmo no meio de uma gravação, que volta para a fila sem gastar tentativa. Também fecha se o jogo avisar que a conta entrou em outro PC. Quando a máquina fica livre, o jogo abre de novo.

### Depois de reiniciar

O XFCE não ativa o `graphical-session.target`, então a unidade do systemd não sobe sozinha no boot. Com o login automático (lightdm `autologin-user`), dois atalhos em `~/.config/autostart` cuidam disso:

- `deploy/steam-silencioso.desktop` abre a Steam minimizada na bandeja. O CS2 precisa dela, e ela não tampa o Frigate.
- `deploy/bnf-clipper.desktop` liga o gravador 1 min depois, para a Steam ter tempo de logar. O gravador abre o CS2 de fundo e retoma a fila, que fica salva em `state.json`.

## Instalação

Como o usuário `gravador`, na sessão gráfica:

```sh
git clone https://github.com/Zuzawerewolf/BNF.git ~/BNF
~/BNF/clipper/deploy/install.sh               # compila, instala o Node, cria a config e a unidade
$EDITOR ~/.config/bnf-clipper/env              # CLIPPER_TOKEN=... e STEAM_API_KEY=...
$EDITOR ~/.config/bnf-clipper/config.json      # confira csgo_dir, display e o gravador
BNF_GC_TOKEN_FILE=~/.config/bnf-clipper/gc-token node ~/BNF/clipper/gc/login.js
set -a; . ~/.config/bnf-clipper/env; set +a
~/bin/bnf-clipper check -config ~/.config/bnf-clipper/config.json
```

O `check` confere:

- o site e os códigos cadastrados;
- os programas;
- a cfg dentro do CS2;
- a permissão do token;
- o login no Game Coordinator.

Antes de ligar o serviço, teste com uma demo local:

```sh
~/bin/bnf-clipper demo   -config ~/.config/bnf-clipper/config.json partida.dem          # lista os lances
~/bin/bnf-clipper record -config ~/.config/bnf-clipper/config.json --dry-run partida.dem # só imprime os comandos
~/bin/bnf-clipper record -config ~/.config/bnf-clipper/config.json -n 1 partida.dem     # grava 1 lance em work/clips
```

Se o vídeo sair adiantado ou atrasado em relação ao lance, ajuste `record.sync`. Por exemplo, `"300ms"` se o gravador começa 0,3 s atrasado. Depois ligue o serviço:

```sh
systemctl --user enable --now bnf-clipper
journalctl --user -u bnf-clipper -f
```

## Estado e disco

Tudo fica em `work` (padrão `~/.local/share/bnf-clipper`):

- `state.json`: a fila de partidas, as partidas feitas nos últimos 60 dias e os lances já mandados. Com isso o gravador não repete nada depois de reiniciar. Se o arquivo ficar ilegível, vai para `state.json.bak`.
- `demos/`: só as 3 demos mais recentes. Cada uma tem de 100 a 400 MB.
- `clips/`: o vídeo cru é apagado logo depois do corte, e o mp4 é apagado quando o site confirma.

Uma partida que falha é tentada de novo mais tarde, com espera crescente, até 6 vezes. Uma partida sem demo (expirada) é pulada.

## Segurança

- Os códigos de autenticação são da Steam de cada pessoa. Eles só permitem listar as próprias partidas e não dão acesso à conta.
- Os códigos saem do site só pela API com token e não ficam no disco do gravador.
- O refresh token do GC fica em `gc-token`, com permissão 600, e a Steam o renova sozinha. Se vazar, troque a senha da conta do gravador.
- O link da demo só é aceito de `*.valve.net`, e o arquivo baixado tem limite de 1,5 GB.
