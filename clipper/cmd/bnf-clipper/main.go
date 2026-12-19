// bnf-clipper é o gravador de clipes da BNF: roda na máquina Linux com GPU e CS2, acha as
// partidas novas da matilha, baixa a demo, grava os melhores lances e manda para o site.
//
//	bnf-clipper run      -config /etc/bnf-clipper/config.json   laço contínuo (systemd)
//	bnf-clipper check    -config ...                           confere site, Steam, GC e ferramentas
//	bnf-clipper demo     -config ... arquivo.dem [--script]    mostra os lances (e o roteiro) de uma demo
//	bnf-clipper record   -config ... arquivo.dem [-n 1]        grava os lances de uma demo local em work/clips
//	bnf-clipper example [-recorder ffmpeg]                     imprime uma configuração de partida
//
// Ambiente: CLIPPER_TOKEN (o mesmo do site) e STEAM_API_KEY.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/config"
	"github.com/Zuzawerewolf/BNF/clipper/internal/console"
	"github.com/Zuzawerewolf/BNF/clipper/internal/cs2dl"
	"github.com/Zuzawerewolf/BNF/clipper/internal/cs2game"
	"github.com/Zuzawerewolf/BNF/clipper/internal/demo"
	"github.com/Zuzawerewolf/BNF/clipper/internal/gc"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
	"github.com/Zuzawerewolf/BNF/clipper/internal/hud"
	"github.com/Zuzawerewolf/BNF/clipper/internal/movie"
	"github.com/Zuzawerewolf/BNF/clipper/internal/runner"
	"github.com/Zuzawerewolf/BNF/clipper/internal/steamapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/studio"
	"github.com/Zuzawerewolf/BNF/clipper/internal/video"
)

func usage() {
	fmt.Fprintln(os.Stderr, "uso: bnf-clipper run|check|demo|record|baixar|example [-config arquivo] [demo.dem | CSGO-código]")
	os.Exit(2)
}

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("bnf-clipper: ")
	if len(os.Args) < 2 {
		usage()
	}
	sub := os.Args[1]
	fs := flag.NewFlagSet(sub, flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/bnf-clipper/config.json", "configuração")
	script := fs.Bool("script", false, "demo: mostra o roteiro de câmera de cada lance")
	catalog := fs.Bool("catalogo", false, "demo: mostra o catálogo inteiro (todos os lances e os vacilos), não só os escolhidos")
	limit := fs.Int("n", 0, "record: grava só os N primeiros lances")
	dry := fs.Bool("dry-run", false, "record: só escreve os comandos de console, sem jogo nem gravador")
	pack := fs.Bool("matilha", false, "record: só lances de quem é da matilha (pergunta ao site)")
	perMatch := fs.Int("por-partida", 0, "record: máximo de lances da partida (0 usa o da config)")
	replace := fs.Bool("substituir", false, "record -enviar: troca o vídeo do lance que já está no site")
	post := fs.Bool("postar", false, "record -enviar: a bot posta os clipes na Central do Abalo")
	only := fs.String("lance", "", "record: só esses lances, como r8:steam64 (vários separados por vírgula)")
	send := fs.Bool("enviar", false, "record: manda os clipes para o site; o nome da demo (sem .dem) é o id da partida")
	recorder := fs.String("recorder", "gsr", "example: gravador de tela, gsr (gpu-screen-recorder) ou ffmpeg (x11grab + NVENC)")
	fs.Parse(os.Args[2:])

	if sub == "example" {
		c := config.Example()
		if *recorder == "ffmpeg" {
			c.Record.Cmd = video.FFmpegNVENC
		}
		b, _ := json.MarshalIndent(c, "", "  ")
		fmt.Println(string(b))
		return
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch sub {
	case "run":
		err = run(ctx, cfg)
	case "check":
		err = check(ctx, cfg)
	case "demo":
		if fs.NArg() != 1 {
			usage()
		}
		err = showDemo(cfg, fs.Arg(0), *script, *catalog)
	case "baixar":
		if fs.NArg() != 1 {
			usage()
		}
		code := fs.Arg(0)
		dst := filepath.Join(cfg.Work, "demos", code+".dem")
		dl := &cs2dl.Downloader{CSGODir: cfg.CS2.CSGODir, Launch: cfg.CS2.Launch, Display: cfg.CS2.Display, Netcon: cfg.CS2.Netcon, Log: log.Printf}
		if err = dl.Get(ctx, code, dst); err == nil {
			fmt.Println(dst)
		}
	case "record":
		if fs.NArg() != 1 {
			usage()
		}
		if *perMatch > 0 {
			cfg.Moments.PerMatch = *perMatch
		}
		if *only != "" {
			cfg.Moments.PerMatch, cfg.Moments.PerPlayer = 1000, 1000
		}
		err = recordLocal(ctx, cfg, fs.Arg(0), *limit, *dry, *pack, *send, *replace, *post, *only)
	default:
		usage()
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}

func secrets() (token, key string, err error) {
	token, key = os.Getenv("CLIPPER_TOKEN"), os.Getenv("STEAM_API_KEY")
	if len(token) < 32 {
		return "", "", errors.New("CLIPPER_TOKEN vazio ou curto (precisa ser o mesmo do site, 32+ caracteres)")
	}
	if key == "" {
		return "", "", errors.New("STEAM_API_KEY vazio")
	}
	return token, key, nil
}

func newStudio(cfg config.Config) *studio.Studio {
	g := &studio.Game{
		CSGODir: cfg.CS2.CSGODir, Launch: cfg.CS2.Launch, Display: cfg.CS2.Display,
		Boot: cfg.CS2.Boot.Duration, LoadWait: cfg.CS2.LoadWait.Duration, Log: log.Printf,
	}
	g.Connect = func() (console.Console, error) {
		switch cfg.CS2.Console {
		case "keybind":
			return &console.Keybind{CfgDir: filepath.Join(cfg.CS2.CSGODir, "cfg"), Key: cfg.CS2.Key, Display: cfg.CS2.Display}, nil
		case "netcon":
			return console.DialNetcon(cfg.CS2.Netcon, cfg.CS2.Boot.Duration)
		}
		return console.DialVConsole(cfg.CS2.VConsole, cfg.CS2.Boot.Duration)
	}
	return &studio.Studio{
		Game:     g,
		Rec:      studio.Recorder{Recorder: &video.Recorder{Cmd: cfg.Record.Cmd, Display: cfg.CS2.Display}},
		Enc:      cfg.Encode,
		Commands: cfg.Commands,
		Director: cfg.Director,
		Settle:   cfg.Record.Settle.Duration,
		Lead:     cfg.Record.Lead.Duration,
		Sync:     cfg.Record.Sync.Duration,
		Hide:     cfg.Record.Hide,
		Log:      log.Printf,
		Verify: func(ctx context.Context, out string, length time.Duration) error {
			f, err := video.Frozen(ctx, cfg.Encode.FFmpeg, out, length)
			if err != nil {
				log.Printf("não deu para conferir o vídeo: %v", err)
				return nil
			}
			if f >= 0.6 {
				return fmt.Errorf("%w (%.0f%% parado)", video.ErrFrozen, f*100)
			}
			return nil
		},
		Shot: func(ctx context.Context, name string) {
			dir := filepath.Join(cfg.Work, "debug")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return
			}
			out := filepath.Join(dir, name+".jpg")
			if err := video.Screenshot(ctx, cfg.Encode.FFmpeg, cfg.CS2.Display, out); err != nil {
				log.Printf("%v", err)
				return
			}
			log.Printf("print da tela em %s", out)
		},
	}
}

// movieStudio liga o gravador quadro a quadro ao runner: grava todos os lances da demo numa
// sessão só do CS2.
type movieStudio struct {
	mv   *movie.Movie
	work string
	demo string
	cine bool
}

func newMovieStudio(cfg config.Config) *movieStudio {
	plugin := cfg.Record.Movie.Plugin
	if plugin == "" {
		plugin = filepath.Join(cfg.Work, "csdm", "libserver.so")
	}
	return &movieStudio{work: filepath.Join(cfg.Work, "movie"), cine: cfg.Record.Movie.Style != "pov", mv: &movie.Movie{
		CSGODir: cfg.CS2.CSGODir, Plugin: plugin, Launch: cfg.CS2.Launch, Display: cfg.CS2.Display,
		FFmpeg: cfg.Encode.FFmpeg, FPS: cfg.Record.Movie.FPS, SwapRB: cfg.Record.Movie.SwapRB, NoBrand: cfg.Record.Movie.NoBrand,
		Extra: cfg.Record.Hide, Log: log.Printf,
		HUD: newHUD(cfg), HUDListen: cfg.Record.Movie.HUD.Listen, HUDEvery: cfg.Record.Movie.HUD.Every, HUDTop: cfg.Record.Movie.HUD.Top,
	}}
}

// newGame monta o CS2 que fica aberto de fundo para o estúdio quadro a quadro.
func newGame(cfg config.Config, ms *movieStudio) *cs2game.Game {
	return &cs2game.Game{
		Launch: cfg.CS2.Launch, Display: cfg.CS2.Display, Netcon: cfg.CS2.Netcon, Front: front(cfg),
		Install: func() (func(), error) { return ms.mv.Install(ms.work) },
		Hooked:  ms.mv.Hooked, Boot: cfg.CS2.Boot.Duration, Log: log.Printf,
		// Esperando: poucos quadros, sem som com a janela atrás e dormindo sem foco.
		Idle: []string{"fps_max 20", "fps_max_ui 20", "engine_no_focus_sleep 50", "snd_mute_losefocus 1"},
		// Gravando: sem dormir sem foco, mas a 90 quadros por segundo de verdade, para o
		// Frigate e o stream do Sunshine não perderem fps (o vídeo não muda: é quadro a quadro).
		Work: []string{"fps_max 90", "fps_max_ui 90", "engine_no_focus_sleep 0", "snd_mute_losefocus 0"},
	}
}

func front(cfg config.Config) string {
	if cfg.CS2.Front == "" {
		return "Frigate"
	}
	return cfg.CS2.Front
}

// newHUD monta o renderizador da HUD; sem record.movie.hud.dir fica sem HUD.
func newHUD(cfg config.Config) *hud.Renderer {
	h := cfg.Record.Movie.HUD
	if h.Dir == "" {
		return nil
	}
	script := h.Script
	if script == "" {
		script = filepath.Join(filepath.Dir(filepath.Clean(h.Dir)), "render", "render.mjs")
	}
	return &hud.Renderer{Node: h.Node, CSHUD: h.Dir, Script: script, Port: h.Port, Log: log.Printf}
}

func (s *movieStudio) Load(_ context.Context, path, _ string) error {
	s.demo = path
	return nil
}

func (s *movieStudio) Record(context.Context, highlight.Match, highlight.Moment, string, string) error {
	return errors.New("o gravador quadro a quadro grava os lances juntos (RecordAll)")
}

func (s *movieStudio) RecordAll(ctx context.Context, m highlight.Match, moments []highlight.Moment, outs []string) error {
	defer func() { cs2Closed.Store(time.Now().Unix()) }()
	takes, _ := movie.Takes(m, moments, outs, s.cine)
	if n := len(moments) - len(takes); n > 0 {
		log.Printf("%d lance(s) sem o número da pessoa na demo; ficam de fora", n)
	}
	return s.mv.Record(ctx, s.demo, takes, int(m.TickRate+0.5), s.work)
}

func newResolver(cfg config.Config) *gc.Resolver {
	return &gc.Resolver{Cmd: cfg.GC.Cmd, Env: []string{"BNF_GC_TOKEN_FILE=" + cfg.GC.TokenFile}, Log: log.Printf}
}

func run(ctx context.Context, cfg config.Config) error {
	token, key, err := secrets()
	if err != nil {
		return err
	}
	st, err := runner.OpenState(filepath.Join(cfg.Work, "state.json"))
	if err != nil {
		return err
	}
	res := newResolver(cfg)
	defer res.Close()
	stu := newStudio(cfg)
	var studioOf runner.Studio = stu
	var game *cs2game.Game
	if cfg.Record.Mode == "movie" {
		ms := newMovieStudio(cfg)
		studioOf = ms
		if cfg.CS2.Resident {
			game = newGame(cfg, ms)
			ms.mv.Game = game
			defer game.Close("gravador parando")
		}
	}
	site := bnfapi.New(cfg.Site, token)
	r := &runner.Runner{
		Site:    site,
		Report:  site.Status,
		Steam:   steamapi.New(key),
		GC:      res,
		Fetch:   &demo.Downloader{Log: log.Printf},
		Studio:  studioOf,
		State:   st,
		Work:    cfg.Work,
		Options: cfg.Moments,
		Poll:    cfg.Poll.Duration,
		Log:     log.Printf,
	}
	if gb := cmp.Or(cfg.Backlog.MaxGB, 15); gb > 0 {
		r.BacklogMax = int64(gb * (1 << 30))
		r.BacklogFree = int64(cmp.Or(cfg.Backlog.MinFreeGB, 20) * (1 << 30))
	}
	if cfg.Download == "cs2" {
		dl := &cs2dl.Downloader{CSGODir: cfg.CS2.CSGODir, Launch: cfg.CS2.Launch, Display: cfg.CS2.Display,
			Netcon: cfg.CS2.Netcon, Log: log.Printf, Closed: func() { cs2Closed.Store(time.Now().Unix()) }}
		if game != nil {
			dl.Game = game
		}
		r.Get = dl.Get
	}
	if len(cfg.Busy) > 0 {
		r.Busy = func(ctx context.Context) (bool, string) { return busy(ctx, cfg.Busy, game != nil, cfg.CS2.Account) }
	}
	if game != nil {
		r.Keep = func(ctx context.Context, b bool, why string) {
			if b {
				game.Close(why)
				return
			}
			if _, err := game.Ensure(ctx); err != nil {
				log.Printf("CS2 de fundo: %v", err)
			}
		}
		// A máquina pode ficar em uso a qualquer hora (Sunshine conectou, abriu um jogo): olha a
		// cada 15 s e fecha o CS2 na hora, mesmo no meio de uma gravação (ela volta para a fila).
		if len(cfg.CS2.FrontFix) > 0 {
			go watchFront(ctx, game, cfg.CS2.Display, cfg.CS2.FrontFix)
		}
		if len(cfg.Busy) > 0 {
			go func() {
				for ctx.Err() == nil {
					if err := cs2game.Sleep(ctx, 15*time.Second); err != nil {
						return
					}
					if !game.Up() {
						continue
					}
					if b, why := busy(ctx, cfg.Busy, true, cfg.CS2.Account); b {
						game.Close(why)
					} else if game.Kicked() {
						game.Close("a conta do CS2 entrou em outro PC")
					}
				}
			}()
		}
	}
	if cfg.CS2.Close && cfg.Record.Mode != "movie" { // no quadro a quadro o jogo fecha sozinho no fim
		r.Release = func() {
			stu.Game.Close()
			cs2Closed.Store(time.Now().Unix())
		}
	}
	log.Printf("rodando: %s, %d partidas na fila", cfg.Site, st.Len())
	return r.Run(ctx)
}

// cs2Closed é quando o gravador fechou o CS2 pela última vez (unix). O CS2, como todo jogo com
// SDL, zera o tempo parado do X enquanto está aberto; sem isso o portão acharia que tem gente no
// PC logo depois de cada gravação. Vai para o comando de busy em BNF_CS2_FECHADO.
var cs2Closed atomic.Int64

// checkGC confere o token e o login da conta do gravador no Game Coordinator.
func checkGC(ctx context.Context, cfg config.Config, say func(bool, string, ...any)) {
	st, err := os.Stat(cfg.GC.TokenFile)
	say(err == nil && st.Mode().Perm()&0o077 == 0, "token do GC em %s (precisa existir com permissão 600) %v", cfg.GC.TokenFile, errOr(err))
	if err != nil {
		return
	}
	res := newResolver(cfg)
	_, err = res.Resolve(ctx, "CSGO-ab3Uz-Z2V5B-K3Y5M-vOhUu-5j5BP") // código qualquer: só testa o login no GC
	res.Close()
	good := err == nil || errors.Is(err, gc.ErrNoDemo) || (err != nil && !isLoginErr(err))
	say(good, "game coordinator %v", errOr(err))
}

// busy roda o comando de cfg.busy: sai 0 com o motivo na saída quando a máquina está em uso, 1
// quando está livre. Qualquer outra coisa (não achou, travou) conta como em uso, por segurança.
func busy(ctx context.Context, cmd []string, resident bool, account string) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Env = os.Environ()
	if t := cs2Closed.Load(); t > 0 {
		c.Env = append(c.Env, "BNF_CS2_FECHADO="+strconv.FormatInt(t, 10))
	}
	if resident {
		// Com o CS2 de fundo, o Sunshine na área de trabalho e alguém mexendo no PC (o Frigate na
		// tela) não seguram a gravação; jogo aberto segura.
		c.Env = append(c.Env, "BNF_FUNDO=1")
	}
	if account != "" {
		c.Env = append(c.Env, "BNF_STEAM_CONTA="+account)
	}
	out, err := c.Output()
	why := strings.TrimSpace(string(out))
	var ee *exec.ExitError
	switch {
	case err == nil:
		if why == "" {
			why = "sem motivo"
		}
		return true, why
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		return false, ""
	default:
		return true, fmt.Sprintf("%s falhou: %v", cmd[0], err)
	}
}

func check(ctx context.Context, cfg config.Config) error {
	ok := true
	say := func(good bool, format string, args ...any) {
		mark := "ok  "
		if !good {
			mark, ok = "FALHA", false
		}
		fmt.Printf("%s %s\n", mark, fmt.Sprintf(format, args...))
	}
	token, key, err := secrets()
	say(err == nil, "segredos no ambiente %v", errOr(err))
	if err == nil {
		ps, err := bnfapi.New(cfg.Site, token).Players(ctx)
		say(err == nil, "site %s: %d com código, %d na matilha %v", cfg.Site, len(ps.Players), len(ps.Pack), errOr(err))
		for _, p := range ps.Players {
			_, err := steamapi.New(key).Next(ctx, p.Steam64, p.Auth, p.Known)
			good := err == nil || errors.Is(err, steamapi.ErrNoNew)
			say(good, "steam: código de %s %v", p.Name, errOr(err))
		}
	}
	for _, bin := range []string{cfg.GC.Cmd[0], cfg.Record.Cmd[0], "ffmpeg", "pgrep"} {
		_, err := exec.LookPath(bin)
		say(err == nil, "programa %s %v", bin, errOr(err))
	}
	if cfg.CS2.Console == "keybind" {
		_, err := exec.LookPath("xdotool")
		say(err == nil, "programa xdotool %v", errOr(err))
	}
	if len(cfg.Busy) > 0 {
		b, why := busy(ctx, cfg.Busy, cfg.CS2.Resident, cfg.CS2.Account)
		state := "livre"
		if b {
			state = "em uso (" + why + "), grava quando liberar"
		}
		say(!strings.Contains(why, "falhou"), "máquina %s", state)
	}
	_, err = os.Stat(filepath.Join(cfg.CS2.CSGODir, "cfg", "bnf_clipper.cfg"))
	say(err == nil, "cfg do gravador em %s/cfg %v", cfg.CS2.CSGODir, errOr(err))
	if cfg.Download == "cs2" {
		say(true, "demos baixadas pelo próprio CS2 (csgo_download_match), sem o login do GC")
	} else {
		checkGC(ctx, cfg, say)
	}
	if !ok {
		return errors.New("alguma coisa falhou")
	}
	return nil
}

func isLoginErr(err error) bool {
	s := err.Error()
	return strings.Contains(s, "não conectou") || strings.Contains(s, "saiu antes") || strings.Contains(s, "subindo")
}

func errOr(err error) string {
	if err == nil {
		return ""
	}
	return "— " + err.Error()
}

func parseLocal(path string) (highlight.Match, map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return highlight.Match{}, nil, err
	}
	defer f.Close()
	// Sem a matilha (fora do run), todo mundo da partida conta.
	m, err := highlight.Parse(f, nil)
	if err != nil {
		return m, nil, err
	}
	all := map[string]bool{}
	for id := range m.Names {
		all[id] = true
	}
	return m, all, nil
}

func showDemo(cfg config.Config, path string, script, catalog bool) error {
	m, all, err := parseLocal(path)
	if err != nil {
		return err
	}
	// Segunda leitura com todo mundo na trilha, para a câmera ter por onde seguir (e as flashes
	// de todo mundo, para o catálogo).
	if script || catalog {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		m, err = highlight.Parse(f, all)
		f.Close()
		if err != nil {
			return err
		}
	}
	moments := highlight.Find(m, all, cfg.Moments)
	if catalog {
		moments = highlight.Catalog(m, all, cfg.Moments)
	}
	fmt.Printf("%s, %.0f ticks/s, %d rounds, %d kills, %d lances\n", m.Map, m.TickRate, len(m.Rounds), len(m.Kills), len(moments))
	for _, mo := range moments {
		fmt.Printf("  r%-2d %-20s nota %5.1f  %5.1fs (cortado %4.1fs em %d)  %s %v\n", mo.Round, m.Names[mo.Steam64], mo.Score, mo.Seconds(m.TickRate), mo.CutSeconds(m.TickRate), len(mo.Parts), mo.Title, mo.Tags)
	}
	if script {
		for i := range moments {
			moments[i].Name = m.Names[moments[i].Steam64]
		}
		fmt.Print(studio.Describe(m, moments, cfg.Commands, cfg.Director))
	}
	return nil
}

func recordLocal(ctx context.Context, cfg config.Config, path string, limit int, dry, onlyPack, send, replace, post bool, only string) error {
	_, all, err := parseLocal(path)
	if err != nil {
		return err
	}
	if onlyPack {
		token, _, err := secrets()
		if err != nil {
			return err
		}
		ps, err := bnfapi.New(cfg.Site, token).Players(ctx)
		if err != nil {
			return fmt.Errorf("perguntando a matilha ao site: %w", err)
		}
		mine := map[string]bool{}
		for _, p := range ps.Pack {
			if all[p.Steam64] {
				mine[p.Steam64] = true
			}
		}
		for _, p := range ps.Players {
			if all[p.Steam64] {
				mine[p.Steam64] = true
			}
		}
		if len(mine) == 0 {
			return errors.New("ninguém da matilha jogou essa partida")
		}
		all = mine
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	m, err := highlight.Parse(f, all)
	f.Close()
	if err != nil {
		return err
	}
	moments := highlight.Find(m, all, cfg.Moments)
	if only != "" {
		if moments, err = pickLances(moments, only); err != nil {
			return err
		}
	}
	if limit > 0 && len(moments) > limit {
		moments = moments[:limit]
	}
	for _, mo := range moments {
		hino := ""
		if mo.Anthem {
			hino = fmt.Sprintf(" (com o hino do MVP, kit %d)", rounds(m)[mo.Round].Music)
		}
		log.Printf("lance: r%d %s nota %.1f, %.1fs: %s%s", mo.Round, m.Names[mo.Steam64], mo.Score, mo.CutSeconds(m.TickRate), mo.Title, hino)
	}
	out := filepath.Join(cfg.Work, "clips")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if cfg.Record.Mode == "movie" {
		outs := make([]string, len(moments))
		for i, mo := range moments {
			outs[i] = filepath.Join(out, fmt.Sprintf("r%02d-%s.mp4", mo.Round, mo.Steam64))
		}
		takes, _ := movie.Takes(m, moments, outs, cfg.Record.Movie.Style != "pov")
		if dry {
			js, _ := json.MarshalIndent(movie.Actions(takes, cfg.Record.Movie.FPS, int(m.TickRate+0.5), cfg.Record.Hide), "", " ")
			fmt.Println(string(js))
			return nil
		}
		ms := newMovieStudio(cfg)
		ms.demo = path
		if cfg.CS2.Resident {
			// Testa o caminho do jogo aberto de fundo; no fim ele fecha.
			ms.mv.Game = newGame(cfg, ms)
			defer ms.mv.Game.(*cs2game.Game).Close("teste acabou")
		}
		err := ms.RecordAll(ctx, m, moments, outs)
		var site *bnfapi.Client
		if send && !errors.Is(err, context.Canceled) {
			token, _, e := secrets()
			if e != nil {
				return errors.Join(err, e)
			}
			site = bnfapi.New(cfg.Site, token)
		}
		matchID := strings.TrimSuffix(filepath.Base(path), ".dem")
		for i, mo := range moments {
			if _, e := os.Stat(outs[i]); e != nil {
				continue
			}
			fmt.Println(outs[i], "—", mo.Title, "—", m.Names[mo.Steam64])
			if site == nil {
				continue
			}
			_, url, dup, e := site.Upload(ctx, bnfapi.Meta{Key: mo.Key(matchID), Steam64: mo.Steam64, Title: mo.Title, Map: m.Map, Replace: replace, Post: post}, outs[i])
			switch {
			case e != nil:
				err = errors.Join(err, fmt.Errorf("mandando %s: %w", mo.Title, e))
			case dup:
				fmt.Println("  já estava no site")
			default:
				fmt.Println("  no site:", url)
			}
		}
		return err
	}
	s := newStudio(cfg)
	if dry {
		s.Game.Launch = nil
		s.Game.LoadWait = 1
		s.Game.Connect = func() (console.Console, error) { return &console.Log{W: os.Stdout}, nil }
		s.Rec = fakeRec{}
		s.Enc = fakeEnc{}
		s.Settle, s.Lead = 1, 1
		s.Verify, s.Shot = nil, nil
	}
	if cfg.CS2.Close && !dry {
		defer s.Game.Close()
	}
	if err := s.Load(ctx, path, "local"); err != nil {
		return err
	}
	for _, mo := range moments {
		mo.Name = m.Names[mo.Steam64]
		file := filepath.Join(out, fmt.Sprintf("r%02d-%s.mp4", mo.Round, mo.Steam64))
		if err := s.Record(ctx, m, mo, out, file); err != nil {
			return err
		}
		fmt.Println(file, "—", mo.Title, "—", mo.Name)
	}
	return nil
}

// pickLances fica só com os lances pedidos, como "r8:steam64,r15:steam64".
func pickLances(moments []highlight.Moment, spec string) ([]highlight.Moment, error) {
	var out []highlight.Moment
	for _, want := range strings.Split(spec, ",") {
		want = strings.TrimSpace(want)
		r, who, ok := strings.Cut(strings.TrimPrefix(want, "r"), ":")
		round, err := strconv.Atoi(r)
		if !ok || err != nil || who == "" {
			return nil, fmt.Errorf("lance %q: use r8:steam64", want)
		}
		found := false
		for _, mo := range moments {
			if mo.Round == round && mo.Steam64 == who {
				out = append(out, mo)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("lance %q não está entre os lances da partida", want)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartTick < out[j].StartTick })
	return out, nil
}

type fakeRec struct{}

func (fakeRec) Start(out string) (studio.Stopper, error) {
	return fakeStop{}, os.WriteFile(out, nil, 0o644)
}

type fakeStop struct{}

func (fakeStop) Stop() error          { return nil }
func (fakeStop) StartedAt() time.Time { return time.Now() }

type fakeEnc struct{}

func (fakeEnc) Run(_ context.Context, _, out string, _, _ time.Duration) error {
	return os.WriteFile(out, nil, 0o644)
}

func rounds(m highlight.Match) map[int]highlight.Round {
	out := map[int]highlight.Round{}
	for _, r := range m.Rounds {
		out[r.Num] = r
	}
	return out
}

// watchFront reabre a janela da frente (o Frigate) quando a tela fica parada duas vezes
// seguidas com o CS2 aberto: o Chromium dela para de desenhar e fica o último quadro do jogo.
// Só com o Frigate ativo: o Grafana do atalho da tela fica parado de propósito.
func watchFront(ctx context.Context, game *cs2game.Game, display string, fix []string) {
	still, last := 0, time.Time{}
	for ctx.Err() == nil {
		if err := cs2game.Sleep(ctx, 15*time.Second); err != nil {
			return
		}
		if !game.Up() || !game.FrontActive() {
			still = 0
			continue
		}
		s, err := cs2game.ScreenStill(ctx, display)
		if err != nil || !s {
			still = 0
			continue
		}
		if still++; still < 2 || time.Since(last) < 5*time.Minute {
			continue
		}
		still, last = 0, time.Now()
		log.Printf("tela parada com o CS2 aberto, reabrindo a janela da frente")
		cmd := exec.CommandContext(ctx, fix[0], fix[1:]...)
		cmd.Env = append(os.Environ(), "DISPLAY="+cmp.Or(display, ":0"))
		if out, err := cmd.CombinedOutput(); err != nil {
			log.Printf("reabrir a janela da frente: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
}
