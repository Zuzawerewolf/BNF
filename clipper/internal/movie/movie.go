// Package movie grava os lances quadro a quadro com o plugin do CS Demo Manager.
//
// O CS2 não tem sistema de plugin. O plugin do CS Demo Manager (github.com/akiver/cs-demo-manager,
// licença MIT) é um libserver.so que o jogo carrega no lugar do próprio, por uma pasta extra no
// gameinfo.gi, e repassa tudo para o libserver.so de verdade. No caminho, ele:
//   - libera o startmovie, escondido no jogo normal;
//   - lê <demo>.json, uma lista de sequências de ações {tick, cmd}, e roda cada comando no tick
//     exato da demo.
//
// Com host_framerate travado, o startmovie salva cada quadro renderizado e o som do jogo num wav.
// O vídeo sai liso e com o som certo, sem captura de tela: não importa o que estiver por cima da
// janela. A receita das ações é a do CS Demo Manager e do cs2-highlight-maker
// (github.com/Ary-x86/cs2-highlight-maker), que já gravam assim no Linux.
package movie

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
	"github.com/Zuzawerewolf/BNF/clipper/internal/hud"
)

// OutW e OutH são o tamanho do vídeo: 1080p em 16:9.
const OutW, OutH = 1920, 1080

// setupTick é o primeiro tick em que o plugin roda ações depois de um pulo para o tick 0.
const setupTick = 96

// Session são os comandos de toda gravação: tela limpa, sem voz, sem telemetria.
var Session = []string{
	"sv_cheats 1",
	"volume 1",
	"cl_hud_telemetry_frametime_show 0",
	"cl_hud_telemetry_net_misdelivery_show 0",
	"cl_hud_telemetry_ping_show 0",
	"cl_hud_telemetry_serverrecvmargin_graph_show 0",
	"cl_trueview_show_status 0",
	"r_show_build_info 0",
	"cl_demo_predict 0",
	"cl_draw_only_deathnotices 1",
	"tv_listen_voice_indices 0",
	"tv_listen_voice_indices_h 0",
	"jpeg_quality 100",
}

// ErrRunning é o CS2 já aberto: ele precisa abrir de novo, com o plugin e o -insecure.
var ErrRunning = errors.New("o CS2 já está aberto; ele precisa abrir de novo com o plugin")

// Take é um lance a gravar: uma ou mais tomadas da demo, emendadas num mp4.
type Take struct {
	Name  string // prefixo do startmovie e dos arquivos (só [a-z0-9_])
	Slot  int    // spec_player <Slot>: o EntityID do controller da pessoa na demo
	Shots []Shot
	Out   string // mp4 final
}

// partName é o prefixo do startmovie de um trecho. O "_" no fim separa o número do trecho do
// número do quadro que o jogo põe depois.
func partName(take string, i int) string { return fmt.Sprintf("%s_p%02d_", take, i) }

type Action struct {
	Tick int    `json:"tick"`
	Cmd  string `json:"cmd"`
}

type Sequence struct {
	Actions []Action `json:"actions"`
}

// Actions monta o roteiro: para cada lance, pula para 1 s antes, trava o host_framerate, pausa uns
// ticks antes do começo (para sumir o escurecido do pulo), segue a pessoa e grava até o fim.
// Pular e dar spec_player no mesmo tick faz o jogo ignorar o spec_player: o pulo vai para um tick
// antes da preparação.
func Actions(takes []Take, fps, tickRate int, extra []string) []Sequence {
	if tickRate <= 0 {
		tickRate = 64
	}
	type job struct {
		name string
		slot int
		shot Shot
	}
	var jobs []job
	for _, t := range takes {
		for i, sh := range t.Shots {
			jobs = append(jobs, job{partName(t.Name, i), t.Slot, sh})
		}
	}
	var seqs []Sequence
	for i, j := range jobs {
		var a []Action
		add := func(tick int, cmds ...string) {
			for _, c := range cmds {
				a = append(a, Action{tick, c})
			}
		}
		sh := j.shot
		setup := max(setupTick+1, sh.Start-tickRate)
		add(setupTick, Session...)
		add(setupTick, extra...)
		add(setupTick, fmt.Sprintf("demo_gototick %d", setup-1))
		add(setup, "spec_show_xray 0", "mp_display_kill_assists 1", fmt.Sprintf("host_framerate %d", fps*max(sh.Slow, 1)))
		// A câmera do começo vai uns ticks antes de gravar e de novo no tick do começo, com um
		// modo só: trocar de modo duas vezes no mesmo tick (1 e logo 3) às vezes fica no
		// primeiro, e o primeiro quadro sai na câmera errada.
		cam := startCams(sh, j.slot)
		add(max(setup+1, sh.Start-8), cam...)
		add(max(setup+1, sh.Start-4), "pause_playback")
		add(sh.Start, cam...)
		add(sh.Start, fmt.Sprintf("startmovie %s jpg wav", j.name))
		for _, c := range sh.Cams {
			if c.Tick > sh.Start && c.Tick < sh.End {
				add(c.Tick, strings.ReplaceAll(c.Cmd, "{slot}", strconv.Itoa(j.slot)))
			}
		}
		add(sh.End, "endmovie")
		if i == len(jobs)-1 {
			add(sh.End+1, "host_framerate 0")
			add(sh.End+2, "quit")
		} else {
			add(sh.End+tickRate, "go_to_next_sequence")
		}
		for k := range a {
			a[k].Cmd = strings.ReplaceAll(a[k].Cmd, "{slot}", strconv.Itoa(j.slot))
		}
		seqs = append(seqs, Sequence{a})
	}
	return seqs
}

// Movie grava os lances de uma demo numa sessão só do jogo.
type Movie struct {
	CSGODir string   // …/game/csgo
	Plugin  string   // libserver.so do CS Demo Manager
	Launch  []string // comando do CS2 (com -insecure); o +playdemo vai no fim
	Display string
	FFmpeg  string
	FPS     int  // padrão 120
	SwapRB  bool // com MSAA ligado o startmovie troca vermelho e azul no Linux: destroca no ffmpeg
	// NoBrand tira a arte de abertura da BNF.
	NoBrand bool
	Extra   []string
	// Timeout é o máximo de uma sessão (padrão 10 min mais 1 min por lance).
	Timeout time.Duration
	// HUD põe a HUD de campeonato por cima (nil desliga). O jogo manda o GSI para HUDListen
	// (o uri do gamestate_integration_bnf.cfg, padrão 127.0.0.1:31982) enquanto grava, e o
	// estado da HUD troca no máximo a cada HUDEvery quadros (padrão: 10 por segundo, 12 quadros a 120 fps).
	HUD       *hud.Renderer
	HUDListen string
	HUDEvery  int
	// HUDTop é a altura, em pixels, da faixa de cima da HUD (placar e radar). Na primeira
	// pessoa, com a arma na tela, só ela aparece; a HUD inteira fica para a terceira pessoa.
	// 0 usa 330; negativo mostra a HUD inteira sempre.
	HUDTop int

	// Game, se não for nil, é o CS2 que fica aberto de fundo: a demo toca nele em vez de abrir
	// e fechar o jogo a cada partida (o plugin já foi instalado por Install quando ele abriu).
	Game Player

	tickRate int
	Log      func(format string, args ...any)
}

// Player toca a demo num CS2 já aberto e espera o roteiro dela acabar (o eco EndMark).
type Player interface {
	Play(ctx context.Context, demo string, timeout time.Duration) error
}

// EndMark é o eco do fim do roteiro quando o jogo fica aberto (no lugar do quit).
const EndMark = "echo bnf_fim_da_demo"

// Resident troca o quit do fim do roteiro pelo EndMark: o jogo fica aberto para a próxima.
func Resident(seqs []Sequence) []Sequence {
	for i := range seqs {
		for j := range seqs[i].Actions {
			if seqs[i].Actions[j].Cmd == "quit" {
				seqs[i].Actions[j].Cmd = EndMark
			}
		}
	}
	return seqs
}

// Install põe o plugin e as pastas de saída do startmovie no lugar para um jogo que vai ficar
// aberto, com os quadros em <work>/frames (a mesma pasta que o Record usa).
func (mv *Movie) Install(work string) (undo func(), err error) {
	return mv.install(filepath.Join(work, "frames"))
}

func (mv *Movie) logf(format string, args ...any) {
	if mv.Log != nil {
		mv.Log(format, args...)
	}
}

func (mv *Movie) fps() int {
	if mv.FPS <= 0 {
		return 120
	}
	return mv.FPS
}

// Hooked diz se o plugin já carregou no jogo aberto.
func (mv *Movie) Hooked() bool {
	b, _ := os.ReadFile(mv.pluginLog())
	return bytes.Contains(b, []byte("Hooked FrameStageNotify"))
}

func (mv *Movie) gameDir() string   { return filepath.Dir(mv.CSGODir) }
func (mv *Movie) pluginDir() string { return filepath.Join(mv.CSGODir, "csdm") }
func (mv *Movie) gameinfo() string  { return filepath.Join(mv.CSGODir, "gameinfo.gi") }
func (mv *Movie) pluginLog() string {
	return filepath.Join(mv.gameDir(), "bin", "linuxsteamrt64", "csdm.log")
}

var safe = regexp.MustCompile(`[^a-z0-9_]+`)

// Name deixa um nome bom para prefixo do startmovie.
func Name(s string) string {
	return strings.Trim(safe.ReplaceAllString(strings.ToLower(s), "_"), "_")
}

// Record toca a demo e grava os lances. work é uma pasta sem espaços (o +playdemo quebra neles)
// onde ficam a cópia da demo e os quadros. Volta quando o jogo fecha e os mp4 estão prontos.
func (mv *Movie) Record(ctx context.Context, demo string, takes []Take, tickRate int, work string) error {
	if len(takes) == 0 {
		return nil
	}
	if strings.ContainsAny(work, " \t") {
		return fmt.Errorf("a pasta de trabalho %q tem espaço; o +playdemo do CS2 quebra nele", work)
	}
	if mv.Game == nil && running() {
		return ErrRunning
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	frames := filepath.Join(work, "frames")
	os.RemoveAll(frames)
	if err := os.MkdirAll(frames, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(frames)
	local := filepath.Join(work, "bnf.dem")
	if err := link(demo, local); err != nil {
		return err
	}
	defer os.Remove(local)
	mv.tickRate = tickRate
	seqs := Actions(takes, mv.fps(), tickRate, mv.Extra)
	if mv.Game != nil {
		seqs = Resident(seqs)
	}
	js, _ := json.MarshalIndent(seqs, "", " ")
	if err := os.WriteFile(local+".json", js, 0o644); err != nil {
		return err
	}
	defer os.Remove(local + ".json")

	if mv.Game == nil {
		undo, err := mv.install(frames)
		if err != nil {
			undo()
			return err
		}
		defer undo()
	}
	var err error

	timeout := mv.Timeout
	if timeout <= 0 {
		timeout = 10*time.Minute + time.Duration(len(takes))*time.Minute
	}
	var capture *hud.Capture
	if mv.HUD != nil {
		addr := mv.HUDListen
		if addr == "" {
			addr = "127.0.0.1:31982"
		}
		if capture, err = hud.Listen(addr, lastFrame(frames)); err != nil {
			mv.logf("sem HUD: %v", err)
		}
	}
	if mv.Game != nil {
		err = mv.Game.Play(ctx, local, timeout)
	} else {
		err = mv.play(ctx, local, timeout)
	}
	var overlays map[string][]int
	hudDir := filepath.Join(work, "hud")
	if capture != nil {
		posts := capture.Close()
		if err == nil {
			defer os.RemoveAll(hudDir)
			if overlays, err = mv.renderHUD(ctx, posts, frames, takes, hudDir); err != nil {
				mv.logf("sem HUD: %v", err)
				overlays, err = nil, nil
			}
		}
	}
	if err != nil {
		return err
	}
	var failed error
	for _, t := range takes {
		if err := mv.encode(ctx, frames, t, hudDir, overlays); err != nil {
			failed = fmt.Errorf("%s: %w", t.Name, err)
			mv.logf("%v", failed)
		}
	}
	return failed
}

// install põe o plugin na pasta csdm, a pasta no gameinfo.gi antes da do jogo e as pastas de
// saída do startmovie (csgo/csdm/movie para os quadros, csgo/movie para o wav) apontando para
// frames. undo desfaz tudo, mesmo depois de erro no meio.
func (mv *Movie) install(frames string) (undo func(), err error) {
	var steps []func()
	undo = func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	}
	bin := filepath.Join(mv.pluginDir(), "bin", "linuxsteamrt64")
	os.RemoveAll(mv.pluginDir())
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return undo, err
	}
	steps = append(steps, func() { os.RemoveAll(mv.pluginDir()) })
	if err := copyFile(mv.Plugin, filepath.Join(bin, "libserver.so")); err != nil {
		return undo, fmt.Errorf("copiando o plugin: %w", err)
	}
	if err := os.Symlink(frames, filepath.Join(mv.pluginDir(), "movie")); err != nil {
		return undo, err
	}
	audio := filepath.Join(mv.CSGODir, "movie")
	if _, err := os.Lstat(audio); errors.Is(err, os.ErrNotExist) {
		if err := os.Symlink(frames, audio); err != nil {
			return undo, err
		}
		steps = append(steps, func() { os.Remove(audio) })
	}

	gi, err := os.ReadFile(mv.gameinfo())
	if err != nil {
		return undo, err
	}
	patched, err := AddSearchPath(gi)
	if err != nil {
		return undo, err
	}
	backup := mv.gameinfo() + ".backup"
	if err := os.WriteFile(backup, gi, 0o644); err != nil {
		return undo, err
	}
	// O plugin volta o gameinfo.gi do backup assim que carrega; isto cobre o jogo não abrir.
	steps = append(steps, func() {
		if b, err := os.ReadFile(backup); err == nil {
			os.WriteFile(mv.gameinfo(), b, 0o644)
			os.Remove(backup)
		}
	})
	if err := os.WriteFile(mv.gameinfo(), patched, 0o644); err != nil {
		return undo, err
	}
	os.Remove(mv.pluginLog())
	return undo, nil
}

var gameLine = regexp.MustCompile(`(?m)^([ \t]*)Game[ \t]+csgo[ \t]*(\r?)$`)

// AddSearchPath põe "Game csgo/csdm" antes do "Game csgo" do gameinfo.gi.
func AddSearchPath(gi []byte) ([]byte, error) {
	if bytes.Contains(gi, []byte("csgo/csdm")) {
		return gi, nil
	}
	loc := gameLine.FindSubmatchIndex(gi)
	if loc == nil {
		return nil, errors.New("gameinfo.gi sem a linha \"Game csgo\"")
	}
	indent, cr := gi[loc[2]:loc[3]], gi[loc[4]:loc[5]] // o gameinfo.gi do CS2 vem com CRLF
	var out []byte
	out = append(out, gi[:loc[0]]...)
	out = append(out, indent...)
	out = append(out, "Game\tcsgo/csdm"...)
	out = append(out, cr...)
	out = append(out, '\n')
	out = append(out, gi[loc[0]:]...)
	return out, nil
}

// play abre o CS2 com a demo e espera ele fechar (o roteiro termina com quit).
func (mv *Movie) play(ctx context.Context, demo string, timeout time.Duration) error {
	if len(mv.Launch) == 0 {
		return errors.New("cs2.launch vazio")
	}
	args := append(append([]string{}, mv.Launch[1:]...), "+playdemo", demo)
	cmd := exec.Command(mv.Launch[0], args...)
	cmd.Env = append(os.Environ(), "SteamAppId=730", "SteamGameId=730")
	if mv.Display != "" {
		cmd.Env = append(cmd.Env, "DISPLAY="+mv.Display)
	}
	mv.logf("abrindo o CS2 com o plugin para gravar quadro a quadro")
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("abrindo o CS2: %w", err)
	}
	go cmd.Wait()
	start := time.Now()
	hooked := false
	seen := false
	for {
		if err := sleep(ctx, 2*time.Second); err != nil {
			kill()
			return err
		}
		up := running()
		seen = seen || up
		if !hooked {
			b, _ := os.ReadFile(mv.pluginLog())
			hooked = bytes.Contains(b, []byte("Hooked FrameStageNotify"))
			if hooked {
				mv.logf("plugin carregado no CS2")
			} else if time.Since(start) > 4*time.Minute {
				kill()
				return errors.New("o plugin não carregou no CS2 em 4 min; um update do CS2 pode ter quebrado o plugin (veja csdm.log)")
			}
		}
		if seen && !up {
			if !hooked {
				return errors.New("o CS2 fechou sem carregar o plugin (veja csdm.log)")
			}
			return nil
		}
		if !seen && time.Since(start) > 3*time.Minute {
			return errors.New("o CS2 não abriu em 3 min")
		}
		if time.Since(start) > timeout {
			kill()
			return fmt.Errorf("a gravação passou de %v", timeout)
		}
	}
}

// renderHUD escolhe o estado do GSI de cada quadro de cada tomada e tira os prints da HUD.
// Devolve, para cada tomada (pelo prefixo dos quadros), o print de cada quadro.
func (mv *Movie) renderHUD(ctx context.Context, posts []hud.Post, frames string, takes []Take, dir string) (map[string][]int, error) {
	if len(posts) == 0 {
		return nil, hud.ErrNoPosts
	}
	every := mv.HUDEvery
	if every <= 0 {
		every = max(mv.fps()/10, 1)
	}
	var states []json.RawMessage
	out := map[string][]int{}
	for _, t := range takes {
		for i := range t.Shots {
			name := partName(t.Name, i)
			jpgs, _, err := rawFiles(frames, name)
			if err != nil {
				continue // o encode reclama
			}
			base := make([]string, len(jpgs))
			for k, j := range jpgs {
				base[k] = filepath.Base(j)
			}
			st, idx := hud.Pick(posts, name, base, every)
			if st == nil {
				mv.logf("%s: sem GSI nessa tomada; vai sem HUD", name)
				continue
			}
			for k := range idx {
				idx[k] += len(states)
			}
			states = append(states, st...)
			out[name] = idx
		}
	}
	os.RemoveAll(dir)
	if err := mv.HUD.Render(ctx, states, dir); err != nil {
		return nil, err
	}
	return out, nil
}

// lastFrame dá o nome do último quadro salvo em frames (os nomes crescem na ordem da gravação).
// Olha a pasta no máximo a cada 50 ms, porque o GSI chega muitas vezes por segundo.
func lastFrame(frames string) func() string {
	var mu sync.Mutex
	var last string
	var at time.Time
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(at) < 50*time.Millisecond {
			return last
		}
		at = time.Now()
		filepath.WalkDir(frames, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if b := d.Name(); strings.HasSuffix(strings.ToLower(b), ".jpg") && b > last {
				last = b
			}
			return nil
		})
		return last
	}
}

// encode faz um vídeo de cada tomada (a lenta com o som esticado) e emenda todos no mp4.
func (mv *Movie) encode(ctx context.Context, frames string, t Take, hudDir string, overlays map[string][]int) error {
	if err := os.MkdirAll(filepath.Dir(t.Out), 0o755); err != nil {
		return err
	}
	var segs []string
	total := 0
	for i, sh := range t.Shots {
		seg := filepath.Join(frames, fmt.Sprintf("%s_seg%d.mp4", t.Name, i))
		name := partName(t.Name, i)
		f := seam
		if i == 0 {
			f.in = fadeIn
			f.card = !mv.NoBrand
		}
		if i == len(t.Shots)-1 {
			f.out = fadeOut
		}
		n, err := mv.encodeShot(ctx, frames, name, sh, seg, hudDir, overlays[name], f)
		if err != nil {
			return fmt.Errorf("tomada %d: %w", i+1, err)
		}
		total += n
		segs = append(segs, seg)
	}
	list := filepath.Join(frames, t.Name+".segs.txt")
	var b strings.Builder
	for _, s := range segs {
		fmt.Fprintf(&b, "file '%s'\n", strings.ReplaceAll(s, "'", `'\''`))
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
		return err
	}
	if err := mv.ffmpeg(ctx, "-f", "concat", "-safe", "0", "-i", list, "-c", "copy", "-movflags", "+faststart", t.Out); err != nil {
		os.Remove(t.Out)
		return err
	}
	mv.logf("%s: %d quadros em %d tomada(s)", filepath.Base(t.Out), total, len(t.Shots))
	return nil
}

// fades são as entradas e saídas de uma tomada, em segundos. O lance abre do preto e fecha
// escurecendo com o som baixando, em vez de cortar seco; nas emendas do meio só o som ganha
// uma rampa curtinha, para não estalar.
type fades struct {
	in, out float64
	// card: a tomada abre com a arte da BNF (brand/card.png) em vez do preto; o vídeo não faz
	// fade de entrada, a arte some por cima dele.
	card bool
}

var seam = fades{in: 0.03, out: 0.03}

const (
	fadeIn  = 0.3
	fadeOut = 1.2
)

// filters devolve o fade do vídeo (vazio nas emendas do meio) e o do som de uma tomada de
// length segundos.
func (f fades) filters(length float64) (video, audio string) {
	in, out := f.in, f.out
	if in+out > length/2 { // tomada curtinha: os fades não podem engolir ela
		k := length / 2 / (in + out)
		in, out = in*k, out*k
	}
	var v, a []string
	if in > 0 {
		a = append(a, fmt.Sprintf("afade=t=in:st=0:d=%.3f", in))
		if in > seam.in && !f.card {
			v = append(v, fmt.Sprintf("fade=t=in:st=0:d=%.3f", in))
		}
	}
	if out > 0 {
		a = append(a, fmt.Sprintf("afade=t=out:st=%.3f:d=%.3f", length-out, out))
		if out > seam.out {
			v = append(v, fmt.Sprintf("fade=t=out:st=%.3f:d=%.3f", length-out, out))
		}
	}
	return strings.Join(v, ","), strings.Join(a, ",")
}

// encodeShot junta os quadros e o wav de uma tomada. Toda tomada sai com som (silêncio se o
// jogo não gravou) e no mesmo formato, para a emenda ser só cópia.
func (mv *Movie) encodeShot(ctx context.Context, frames, name string, sh Shot, out, hudDir string, overlay []int, f fades) (int, error) {
	jpgs, wav, err := rawFiles(frames, name)
	if err != nil {
		return 0, err
	}
	fps := mv.fps()
	list := filepath.Join(frames, name+".txt")
	var b strings.Builder
	dur := strconv.FormatFloat(1/float64(fps), 'f', 6, 64)
	for _, f := range jpgs {
		fmt.Fprintf(&b, "file '%s'\nduration %s\n", strings.ReplaceAll(f, "'", `'\''`), dur)
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o644); err != nil {
		return 0, err
	}
	length := strconv.FormatFloat(float64(len(jpgs))/float64(fps), 'f', 4, 64)
	args := []string{"-f", "concat", "-safe", "0", "-i", list}
	af := "aresample=48000,apad"
	if wav != "" {
		args = append(args, "-i", wav)
		if sh.Slow > 1 {
			af = fmt.Sprintf("atempo=%s,", strconv.FormatFloat(1/float64(sh.Slow), 'f', 4, 64)) + af
		}
	} else {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
	}
	// O vídeo sai sempre em 1920x1080 (16:9, pixel quadrado), qualquer que seja a resolução do
	// jogo: menor ou de outro formato ganha borda preta, sem esticar.
	base := "[0:v]"
	if mv.SwapRB {
		base += "colorchannelmixer=rr=0:rb=1:br=1:bb=0,"
	}
	base += fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1,format=yuv420p", OutW, OutH, OutW, OutH)
	vf := base + "[v]"
	if len(overlay) == len(jpgs) {
		hl, err := hudList(frames, name, hudDir, overlay, fps)
		if err != nil {
			return 0, err
		}
		args = append(args, "-f", "concat", "-safe", "0", "-i", hl)
		hud := fmt.Sprintf("[2:v]scale=%d:%d,format=rgba", OutW, OutH)
		vf = base + "[b];" + hud + "[h];[b][h]overlay=0:0:eof_action=repeat,format=yuv420p[v]"
		if top := mv.hudTop(); top > 0 {
			full := enableExpr(chaseWindows(sh, mv.tickRate))
			vf = base + "[b];" + hud + ",split[h][hh];[hh]crop=iw:" + strconv.Itoa(top) + ":0:0[ht];" +
				"[b][h]overlay=0:0:eof_action=repeat:enable='" + full + "'[x];" +
				"[x][ht]overlay=0:0:eof_action=repeat:enable='not(" + full + ")',format=yuv420p[v]"
		}
	}
	fv, fa := f.filters(float64(len(jpgs)) / float64(fps))
	if fv != "" {
		vf = strings.TrimSuffix(vf, "[v]") + "," + fv + "[v]"
	}
	if fa != "" {
		af += "," + fa
	}
	if f.card {
		inputs := 2
		if len(overlay) == len(jpgs) {
			inputs = 3
		}
		var err error
		if vf, args, err = mv.brand(frames, vf, args, inputs, fps); err != nil {
			return 0, err
		}
	}
	args = append(args, "-filter_complex", vf, "-map", "[v]", "-map", "1:a", "-af", af, "-r", strconv.Itoa(fps), "-t", length,
		"-aspect", "16:9", "-c:v", "h264_nvenc", "-preset", "p5", "-rc", "vbr", "-cq", "23", "-b:v", "0", "-maxrate", "20M", "-bufsize", "40M",
		"-c:a", "aac", "-b:a", "192k", "-ac", "2", out)
	return len(jpgs), mv.ffmpeg(ctx, args...)
}

// A marca da BNF: no começo do lance, a arte com o logo e o lema no lugar do preto, sumindo por
// cima do jogo. Com ela o primeiro quadro, que vira a capa no Telegram, no Discord e no
// navegador, é o logo e não uma tela preta. Dentro do lance não vai marca nenhuma.

//go:embed brand/card.png
var brandFS embed.FS

const (
	brandCardHold = 0.45 // a arte fica inteira
	brandCardFade = 0.45 // e some por cima do lance
)

// brandCard põe a arte na pasta de trabalho (o ffmpeg lê de arquivo).
func brandCard(dir string) (string, error) {
	card := filepath.Join(dir, "bnf-card.png")
	if _, err := os.Stat(card); err == nil {
		return card, nil
	}
	raw, err := brandFS.ReadFile("brand/card.png")
	if err != nil {
		return "", err
	}
	return card, os.WriteFile(card, raw, 0o644)
}

// brand acrescenta a arte de abertura ao filtro da primeira tomada. inputs é quantas entradas o
// ffmpeg já tem.
func (mv *Movie) brand(dir, vf string, args []string, inputs, fps int) (string, []string, error) {
	card, err := brandCard(dir)
	if err != nil {
		return vf, args, err
	}
	args = append(args, "-loop", "1", "-framerate", strconv.Itoa(fps), "-t", strconv.FormatFloat(brandCardHold+brandCardFade, 'f', 3, 64), "-i", card)
	vf = strings.TrimSuffix(vf, "[v]") + fmt.Sprintf("[vb];[%d:v]scale=%d:%d,format=rgba,fade=t=out:st=%.3f:d=%.3f:alpha=1[cd];[vb][cd]overlay=0:0:eof_action=pass,format=yuv420p[v]",
		inputs, OutW, OutH, brandCardHold, brandCardFade)
	return vf, args, nil
}

// hudList escreve a lista do concat com o print da HUD de cada quadro, juntando os quadros
// seguidos com o mesmo print.
func hudList(frames, name, hudDir string, overlay []int, fps int) (string, error) {
	var b strings.Builder
	dur := 1 / float64(fps)
	esc := func(s string) string { return strings.ReplaceAll(s, "'", `'\''`) }
	for i := 0; i < len(overlay); {
		j := i
		for j < len(overlay) && overlay[j] == overlay[i] {
			j++
		}
		fmt.Fprintf(&b, "file '%s'\nduration %s\n", esc(hud.Image(hudDir, overlay[i])), strconv.FormatFloat(float64(j-i)*dur, 'f', 6, 64))
		i = j
	}
	// O concat ignora a duração do último arquivo se ele não vier repetido.
	fmt.Fprintf(&b, "file '%s'\n", esc(hud.Image(hudDir, overlay[len(overlay)-1])))
	list := filepath.Join(frames, name+"hud.txt")
	return list, os.WriteFile(list, []byte(b.String()), 0o644)
}

func (mv *Movie) ffmpeg(ctx context.Context, args ...string) error {
	ff := mv.FFmpeg
	if ff == "" {
		ff = "ffmpeg"
	}
	args = append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...)
	out, err := exec.CommandContext(ctx, ff, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// rawFiles acha os quadros (<nome>*.jpg, em qualquer subpasta) e o wav do lance.
func rawFiles(dir, name string) (jpgs []string, wav string, err error) {
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		base := filepath.Base(p)
		if !strings.HasPrefix(base, name) {
			return nil
		}
		switch strings.ToLower(filepath.Ext(base)) {
		case ".jpg":
			jpgs = append(jpgs, p)
		case ".wav":
			wav = p
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if len(jpgs) == 0 {
		return nil, "", errors.New("o startmovie não deixou nenhum quadro")
	}
	sort.Strings(jpgs)
	return jpgs, wav, nil
}

func running() bool { return exec.Command("pgrep", "-x", "cs2").Run() == nil }

func kill() {
	exec.Command("pkill", "-x", "cs2").Run()
	time.Sleep(3 * time.Second)
	exec.Command("pkill", "-9", "-x", "cs2").Run()
}

func link(src, dst string) error {
	os.Remove(dst)
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Takes converte os lances em tomadas. Lance sem slot conhecido fica de fora. Com cine, cada
// lance ganha as câmeras de Direct; sem, é só a primeira pessoa nos trechos.
func Takes(m highlight.Match, moments []highlight.Moment, outs []string, cine bool) ([]Take, []int) {
	var takes []Take
	var idx []int
	for i, mo := range moments {
		slot := m.Slots[mo.Cam()]
		if slot <= 0 {
			continue
		}
		takes = append(takes, Take{
			Name:  fmt.Sprintf("bnf%02d_%s", i, Name(mo.Steam64)),
			Slot:  slot,
			Shots: Direct(m, mo, cine),
			Out:   outs[i],
		})
		idx = append(idx, i)
	}
	return takes, idx
}

// startCams são os comandos de câmera do começo da tomada: o modo (primeira pessoa, se a tomada
// não diz outro), a pessoa e o resto dos comandos do começo.
func startCams(sh Shot, slot int) []string {
	mode := "spec_mode 1"
	var rest []string
	for _, c := range sh.Cams {
		if c.Tick > sh.Start {
			continue
		}
		cmd := strings.ReplaceAll(c.Cmd, "{slot}", strconv.Itoa(slot))
		switch {
		case strings.HasPrefix(cmd, "spec_mode "):
			mode = cmd
		case strings.HasPrefix(cmd, "spec_player "):
		default:
			rest = append(rest, cmd)
		}
	}
	return append([]string{mode, fmt.Sprintf("spec_player %d", slot)}, rest...)
}

func (mv *Movie) hudTop() int {
	if mv.HUDTop == 0 {
		return 330
	}
	return mv.HUDTop
}

// chaseWindows são os trechos da tomada, em segundos do vídeo dela, com a câmera em terceira
// pessoa (ou livre): sem arma na tela, a HUD aparece inteira.
func chaseWindows(sh Shot, tickRate int) [][2]float64 {
	if tickRate <= 0 {
		tickRate = 64
	}
	slow := float64(max(sh.Slow, 1))
	at := func(tick int) float64 { return float64(tick-sh.Start) / float64(tickRate) * slow }
	pov := func(cmd string) bool { return cmd == "spec_mode 1" || cmd == "spec_mode 2" }
	inPOV := true
	for _, c := range sh.Cams {
		if c.Tick <= sh.Start && strings.HasPrefix(c.Cmd, "spec_mode ") {
			inPOV = pov(c.Cmd)
		}
	}
	var out [][2]float64
	from := 0.0
	for _, c := range sh.Cams {
		if c.Tick <= sh.Start || c.Tick >= sh.End || !strings.HasPrefix(c.Cmd, "spec_mode ") || pov(c.Cmd) == inPOV {
			continue
		}
		if !inPOV {
			out = append(out, [2]float64{from, at(c.Tick)})
		}
		inPOV, from = pov(c.Cmd), at(c.Tick)
	}
	if !inPOV {
		out = append(out, [2]float64{from, at(sh.End) + 1})
	}
	return out
}

// enableExpr vira os trechos numa expressão do enable do ffmpeg.
func enableExpr(ws [][2]float64) string {
	if len(ws) == 0 {
		return "0"
	}
	var parts []string
	for _, w := range ws {
		parts = append(parts, fmt.Sprintf("between(t,%.4f,%.4f)", w[0], w[1]))
	}
	return strings.Join(parts, "+")
}
