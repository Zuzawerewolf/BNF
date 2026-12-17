# Gravador de clipes da BNF

Roda num PC Linux com GPU NVIDIA e CS2 instalado. Faz sozinho o que o Allstar fazia:

1. **Partida nova.** A cada 2 minutos pergunta ao site quem cadastrou os códigos com `/demos`. Depois pergunta à Steam (`GetNextMatchSharingCode`) se essa pessoa jogou partida nova.
2. **Link da demo.** Troca o código da partida pelo link da demo no Game Coordinator do CS2 (`gc/resolve.js`, com `steam-user` e `globaloffensive`), logado numa conta própria do gravador.
3. **Download.** Baixa o `.dem.bz2` do servidor de replay da Valve. Logo depois da partida a Valve leva alguns minutos para pôr a demo no ar; o gravador insiste por até 40 minutos.
4. **Lances.** Lê a demo com o [demoinfocs-golang](https://github.com/markus-wa/demoinfocs-golang) e escolhe os lances da matilha pela mesma conta fixa e explicável da Nota do Grupo (`internal/highlight`): multikill, clutch, wallbang, noscope, pela smoke, cego, no ar, faca. São no máximo 4 por partida e 2 por pessoa.
5. **Gravação.** Abre a demo no CS2 de verdade e, para cada lance:
   - pula para o começo (`demo_gototick`);
   - segue a pessoa (`spec_player_by_accountid`);
   - liga o gravador de tela (gpu-screen-recorder, com NVENC);
   - solta a demo seguindo o roteiro de câmera (`internal/director`).
6. **Envio.** Corta e comprime com o ffmpeg (H.264, faststart, fade de 0,25 s) e manda para `/api/clipper/clips`. No site o clipe aparece com a marca "gravado pela BNF".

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

Os comandos de câmera ficam em `commands` na configuração, porque mudam entre versões do CS2. Na primeira semana confira no jogo se `spec_player_by_accountid`, `spec_mode 4/6` e `spec_goto` fazem o esperado; se não fizerem, troque o modelo (por exemplo `"spectate": "spec_player \"{name}\""`).

## Console do jogo

Há dois jeitos, escolhidos em `cs2.console`:

- `vconsole` (padrão): o CS2 aberto com `-tools` escuta na porta TCP 29000, o canal do VConsole2. O gravador manda pacotes `CMND` e copia a versão do protocolo do primeiro pacote que o jogo envia.
- `keybind`: o gravador escreve os comandos em `cfg/bnf_cmd.cfg` e aperta F13 com o `xdotool`. O `bnf_clipper.cfg` liga F13 a `exec bnf_cmd`. Funciona sem `-tools`, mas cada envio leva uns 120 ms; serve bem para o estilo `pov`. No `cine` a câmera livre fica travada.

## Máquina

- **Usuário e tela.** Linux com X11 (Xorg) e o driver da NVIDIA. Crie um usuário `gravador` com login automático numa sessão gráfica leve, como Openbox ou XFCE. A Steam e o CS2 rodam nessa sessão.
- **Sem monitor.** Use um plug HDMI falso de 1080p, que é o jeito mais confiável, ou a tela virtual de `deploy/xorg-nvidia-headless.conf`.
- **Pacotes.**
  - `steam`
  - `ffmpeg`
  - `nodejs` 18 ou mais novo, com `npm`
  - `golang` 1.26
  - [`gpu-screen-recorder`](https://git.dec05eba.com/gpu-screen-recorder/about/)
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
- `cs2.close` fecha o CS2 quando o gravador larga a tela (fila vazia ou máquina em uso). Só fecha o jogo que ele mesmo abriu.
- `deploy/ocupado.sh` considera em uso quando o Sunshine tem cliente conectado, quando há um jogo da Steam aberto que não é o CS2 ou quando alguém mexeu no teclado ou mouse há menos de `BNF_IDLE_MIN` minutos (padrão 10).
- Se o lance começar e alguém conectar no Sunshine, a pessoa vê o CS2 até o fim daquele lance, que leva uns 30 s.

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
