// Package runner é o laço do gravador: procura partidas novas da matilha, baixa a demo, acha os
// lances, grava e manda para o site.
package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/demo"
	"github.com/Zuzawerewolf/BNF/clipper/internal/gc"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
	"github.com/Zuzawerewolf/BNF/clipper/internal/steamapi"
)

// Site é a parte da API do site que o laço usa.
type Site interface {
	Players(ctx context.Context) (bnfapi.Players, error)
	Advance(ctx context.Context, steam64, from, to string) error
	Broken(ctx context.Context, steam64, reason string) error
	Upload(ctx context.Context, m bnfapi.Meta, videoPath string) (id, url string, duplicate bool, err error)
}

type Steam interface {
	Next(ctx context.Context, steam64, auth, known string) (string, error)
}

type Resolver interface {
	Resolve(ctx context.Context, code string) (gc.Result, error)
}

type Fetcher interface {
	Fetch(ctx context.Context, link, dst string) error
}

// Studio carrega a demo no jogo e grava um lance.
type Studio interface {
	Load(ctx context.Context, demoPath, name string) error
	Record(ctx context.Context, m highlight.Match, mo highlight.Moment, work, out string) error
}

// Batch é um estúdio que grava todos os lances de uma demo numa sessão só do jogo, como o
// gravador quadro a quadro. RecordAll deixa cada mp4 em outs[i]; lance que não saiu fica sem
// arquivo.
type Batch interface {
	RecordAll(ctx context.Context, m highlight.Match, moments []highlight.Moment, outs []string) error
}

type Runner struct {
	Site  Site
	Steam Steam
	GC    Resolver
	Fetch Fetcher
	// Get baixa a demo direto pelo código (pelo próprio CS2) e deixa em dst. Com ele o GC e o
	// Fetch não são usados.
	Get     func(ctx context.Context, code, dst string) error
	Studio  Studio
	State   *State
	Work    string // pasta de trabalho (demos e vídeos)
	Options highlight.Options
	// Poll é o intervalo entre as buscas de partida nova (padrão 2 min).
	Poll time.Duration
	// MaxTries é quantas vezes tentar uma partida antes de desistir (padrão 6).
	MaxTries int
	// Demo que não chegou (gc.ErrNotYet) volta para a fila e tenta de novo a cada NotYetWait
	// (padrão 10 min), sem contar tentativa, até MaxAge depois de a partida entrar na fila
	// (padrão 3 h). Aí desiste.
	NotYetWait time.Duration
	MaxAge     time.Duration
	// KeepDemos é quantas demos guardar no disco (padrão 20: os lances pedidos usam as recentes).
	KeepDemos int
	// BacklogMax é quanto o backlog (os lances gravados de antemão, em prontos/) pode ocupar, em
	// bytes. 0 desliga. BacklogFree é o mínimo de disco livre para continuar gravando.
	BacklogMax  int64
	BacklogFree int64
	// Parse lê a demo (troca nos testes).
	Parse func(path string, pack map[string]bool) (highlight.Match, error)
	Log   func(format string, args ...any)
	Now   func() time.Time
	// Busy diz se a tela está em uso por outra coisa (Sunshine, jogo, alguém no PC) e o motivo.
	// Enquanto estiver, nada é gravado e as partidas esperam na fila. Nil: sempre livre.
	Busy func(ctx context.Context) (bool, string)
	// Release é chamado quando o gravador larga a tela (fila vazia ou máquina em uso) depois de
	// ter gravado, para fechar o jogo. Nil: o jogo fica aberto.
	Release func()
	// Report manda o quadro (fila, feitas, média) para o site, para o /fila da bot. Nil: não manda.
	Report func(ctx context.Context, st bnfapi.Status) error

	wasBusy bool
	busyWhy string
	// Keep, se não for nil, roda a cada volta com o estado da máquina: abre o CS2 de fundo
	// quando ela está livre e fecha quando está em uso.
	Keep     func(ctx context.Context, busy bool, why string)
	current  string
	uploaded int
	reportOK bool

	// repMu deixa um envio do quadro por vez (o relógio da barra também manda); job é o que
	// está sendo feito agora, para a barra de progresso.
	// quiet: gravando o backlog, sem barra de progresso. back guarda a lista do backlog e a
	// assinatura das demos de onde ela saiu; backBad conta as falhas de cada lance.
	quiet    bool
	backUsed bool
	back     []backItem
	backSig  string
	backBad  map[string]int

	repMu sync.Mutex
	jobMu sync.Mutex
	job   *bnfapi.Progress
	// renders são os lances pedidos que o site mandou na última consulta; tried conta as
	// tentativas de cada um e gone guarda os já resolvidos até o site parar de mandar.
	renders    []bnfapi.Render
	tried      map[string]int
	gone       map[string]bool
	pack       map[string]string
	backfilled bool
}

// report manda o quadro; avisa no log só quando passa a falhar.
func (r *Runner) report(ctx context.Context) {
	if r.Report == nil || ctx.Err() != nil {
		return
	}
	busy := ""
	if r.wasBusy {
		busy = r.busyWhy
		if busy == "" {
			busy = "em uso"
		}
	}
	r.repMu.Lock()
	defer r.repMu.Unlock()
	st := r.State.Board(r.current, busy)
	r.jobMu.Lock()
	if r.job != nil {
		j := *r.job
		st.Job = &j
	}
	r.jobMu.Unlock()
	err := r.Report(ctx, st)
	if err != nil && r.reportOK {
		r.logf("mandando a fila ao site: %v", err)
	}
	r.reportOK = err == nil
}

// shareCode é o formato do código de compartilhamento de partida.
var shareCode = regexp.MustCompile(`^CSGO(-[A-Za-z0-9]{5}){5}$`)

// ErrBusy: a máquina ficou em uso no meio da partida. Ela volta para a fila sem contar tentativa.
var ErrBusy = errors.New("máquina em uso")

func (r *Runner) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log(format, args...)
	}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Run roda até o ctx acabar.
func (r *Runner) Run(ctx context.Context) error {
	poll := r.Poll
	if poll <= 0 {
		poll = 2 * time.Minute
	}
	for {
		pack, err := r.Discover(ctx)
		if err != nil {
			r.logf("buscando partidas: %v", err)
		}
		b := r.busy(ctx)
		if r.Keep != nil {
			r.Keep(ctx, b, r.busyWhy)
		}
		if pack != nil {
			r.pack = pack
			if !r.backfilled {
				r.backfilled = true
				r.BackfillCatalogs(ctx, pack)
			}
		}
		r.report(ctx)
		used := r.Drain(ctx, pack)
		r.report(ctx)
		// Sem fila e sem pedido, grava um lance do backlog e volta a olhar a fila e os pedidos.
		if !used && pack != nil && r.Backlog(ctx, pack) {
			r.backUsed = true
			continue
		}
		if r.backUsed && r.Release != nil { // acabou o backlog (ou a máquina ficou ocupada)
			r.Release()
		}
		r.backUsed = false
		if err := r.waitRenders(ctx, poll); err != nil {
			return err
		}
	}
}

// Drain grava a fila enquanto a máquina estiver livre e, se gravou algo, larga a tela no fim.
// Diz se gravou.
func (r *Runner) Drain(ctx context.Context, pack map[string]string) bool {
	used := false
	// Lance pedido passa na frente: tem gente esperando por ele.
	if r.drainRenders(ctx, pack) {
		used = true
	}
	for ctx.Err() == nil {
		if _, ok := r.State.Ready(r.now()); !ok || pack == nil {
			break // fila vazia, ou sem a matilha não dá para saber de quem gravar
		}
		if r.busy(ctx) {
			break
		}
		job, _ := r.State.Ready(r.now())
		used = true
		if errors.Is(r.Process(ctx, job, pack), ErrBusy) {
			break
		}
		r.drainRenders(ctx, pack)
	}
	if used && r.Release != nil {
		r.Release()
	}
	return used
}

// busy pergunta se a máquina está em uso e avisa no log só quando isso muda.
func (r *Runner) busy(ctx context.Context) bool {
	if r.Busy == nil {
		return false
	}
	b, why := r.Busy(ctx)
	r.busyWhy = why
	if b && !r.wasBusy {
		r.logf("máquina em uso (%s): gravação em espera, %d na fila", why, r.State.Len())
	} else if !b && r.wasBusy {
		r.logf("máquina livre, voltando a gravar")
	}
	r.wasBusy = b
	return b
}

// Discover pergunta à Steam se cada pessoa com código cadastrado jogou partida nova, põe na fila
// e avança o código no site. Devolve a matilha (steam64 -> nome).
func (r *Runner) Discover(ctx context.Context) (map[string]string, error) {
	ps, err := r.Site.Players(ctx)
	if err != nil {
		return nil, err
	}
	pack := map[string]string{}
	for _, p := range ps.Pack {
		pack[p.Steam64] = p.Name
	}
	r.setRenders(ps.Renders)
	// Partidas pedidas pela bot (/gravar).
	for _, q := range ps.Requests {
		if _, ok := pack[q.Steam64]; !ok || !shareCode.MatchString(q.Code) {
			continue
		}
		added, err := r.State.Enqueue(q.Code, q.Steam64, r.now())
		if err != nil {
			return pack, err
		}
		if added {
			r.logf("%s: partida pedida %s", pack[q.Steam64], q.Code)
		}
	}
	for _, p := range ps.Players {
		pack[p.Steam64] = p.Name
		known := p.Known
		// A partida do código que a pessoa cadastrou também vira clipe: quem acabou de
		// cadastrar recebe o da partida que acabou de jogar. Já feita, não entra de novo.
		if shareCode.MatchString(known) {
			if added, err := r.State.Enqueue(known, p.Steam64, r.now()); err != nil {
				return pack, err
			} else if added {
				r.logf("%s: partida do cadastro %s", p.Name, known)
			}
		}
		for range 30 { // a Steam dá um código por vez; quem jogou muito tem fila
			code, err := r.Steam.Next(ctx, p.Steam64, p.Auth, known)
			if errors.Is(err, steamapi.ErrNoNew) {
				break
			}
			if errors.Is(err, steamapi.ErrAuth) || errors.Is(err, steamapi.ErrKnown) {
				r.logf("%s: %v", p.Name, err)
				if berr := r.Site.Broken(ctx, p.Steam64, err.Error()); berr != nil {
					r.logf("avisando o site: %v", berr)
				}
				break
			}
			if err != nil {
				r.logf("%s: steam: %v", p.Name, err)
				break
			}
			added, err := r.State.Enqueue(code, p.Steam64, r.now())
			if err != nil {
				return pack, err
			}
			if added {
				r.logf("%s: partida nova %s", p.Name, code)
			}
			if err := r.Site.Advance(ctx, p.Steam64, known, code); err != nil {
				// O site recusa se o código conhecido mudou por lá (a pessoa trocou): para e
				// recomeça na próxima rodada a partir do que o site tiver.
				r.logf("%s: avançando no site: %v", p.Name, err)
				break
			}
			known = code
		}
	}
	return pack, nil
}

// Process grava uma partida da fila e devolve o erro (já tratado na fila).
func (r *Runner) Process(ctx context.Context, job Job, pack map[string]string) error {
	start := r.now()
	r.current, r.uploaded = job.Code, 0
	r.report(ctx)
	err := r.process(ctx, job, pack)
	r.current = ""
	took := r.now().Sub(start)
	defer r.report(ctx)
	switch {
	case err == nil:
		r.State.Finish(job.Code, r.now())
		r.State.Note(job.Code, job.Steam64, r.uploaded, false, took, r.now())
	case ctx.Err() != nil:
	case errors.Is(err, ErrBusy):
		// Os lances já mandados ficam marcados; os outros saem quando a máquina ficar livre.
	case errors.Is(err, gc.ErrNoDemo), errors.Is(err, demo.ErrGone) && job.Tries >= 2:
		r.logf("%s: sem demo, pulando: %v", job.Code, err)
		r.State.Finish(job.Code, r.now())
		r.State.Note(job.Code, job.Steam64, 0, true, took, r.now())
	case errors.Is(err, gc.ErrNotYet):
		wait, age := cmp.Or(r.NotYetWait, 10*time.Minute), cmp.Or(r.MaxAge, 3*time.Hour)
		if gaveUp, _ := r.State.Wait(job.Code, err, r.now(), wait, age); gaveUp {
			r.State.Note(job.Code, job.Steam64, 0, true, took, r.now())
			r.logf("%s: desisti, a demo não saiu em %s: %v", job.Code, age, err)
		} else {
			r.logf("%s: %v (volta para a fila, tento de novo em %s)", job.Code, err, wait)
		}
	default:
		max := r.MaxTries
		if max <= 0 {
			max = 6
		}
		gaveUp, _ := r.State.Fail(job.Code, err, r.now(), max)
		if gaveUp {
			r.State.Note(job.Code, job.Steam64, r.uploaded, true, took, r.now())
			r.logf("%s: desisti depois de %d tentativas: %v", job.Code, max, err)
		} else {
			r.logf("%s: %v (tento de novo mais tarde)", job.Code, err)
		}
	}
	return err
}

func (r *Runner) process(ctx context.Context, job Job, pack map[string]string) error {
	defer r.setJob(nil)
	path, matchID, res, err := r.fetchDemo(ctx, job.Code, "")
	if err != nil {
		return err
	}
	r.stage(ctx, "", job.Code, StageRead, 20)
	in := map[string]bool{}
	for id := range pack {
		in[id] = true
	}
	parse := r.Parse
	if parse == nil {
		parse = parseFile
	}
	m, err := parse(path, in)
	if err != nil {
		return err
	}
	opts := r.Options
	if opts == (highlight.Options{}) {
		opts = highlight.Defaults()
	}
	moments := highlight.Find(m, in, opts)
	r.sendCatalog(ctx, job.Code, matchID, m, in, pack, res.MatchTime)
	feature := map[string][]string{}
	var mvpLine highlight.PlayerLine
	if play, mvp, line := highlight.Features(m, in, moments); play >= 0 {
		feature[moments[play].Key(matchID)] = append(feature[moments[play].Key(matchID)], "jogada")
		if mvp >= 0 {
			feature[moments[mvp].Key(matchID)] = append(feature[moments[mvp].Key(matchID)], "mvp")
			mvpLine = line
		}
	}
	var todo []highlight.Moment
	for _, mo := range moments {
		if !r.State.HasClip(mo.Key(matchID)) {
			if name := pack[mo.Steam64]; name != "" {
				mo.Name = name
			}
			todo = append(todo, mo)
		}
	}
	r.logf("%s: %s, %d rounds, %d lances (%d novos)", job.Code, m.Map, len(m.Rounds), len(moments), len(todo))
	if len(todo) == 0 {
		return nil
	}
	// O download e a leitura podem ter levado minutos: confere de novo antes de tomar a tela.
	if r.busy(ctx) {
		return ErrBusy
	}
	r.stage(ctx, "", job.Code, StageOpen, 25)
	if err := r.Studio.Load(ctx, path, matchID); err != nil {
		return fmt.Errorf("abrindo a demo no jogo: %w", err)
	}
	// A barra anda pelo tempo que uma partida costuma levar (a média tira download e envio).
	stop := r.ticking(ctx, "", job.Code, 30, 90, time.Duration(float64(r.State.MatchAvg())*0.75))
	defer stop()
	clips := filepath.Join(r.Work, "clips")
	if err := os.MkdirAll(clips, 0o755); err != nil {
		return err
	}
	var failed error
	outs := make([]string, len(todo))
	for i, mo := range todo {
		outs[i] = filepath.Join(clips, safeName.ReplaceAllString(mo.Key(matchID), "_")+".mp4")
	}
	batch, isBatch := r.Studio.(Batch)
	if isBatch {
		for _, out := range outs {
			os.Remove(out)
		}
		if err := batch.RecordAll(ctx, m, todo, outs); err != nil {
			failed = fmt.Errorf("gravando: %w", err)
			r.logf("%v", failed)
			if ctx.Err() != nil {
				return failed
			}
			// O jogo fechou porque a máquina ficou em uso: volta para a fila sem contar tentativa.
			if r.busy(ctx) {
				return ErrBusy
			}
		}
	}
	for i, mo := range todo {
		if !isBatch && i > 0 && r.busy(ctx) {
			return ErrBusy
		}
		key := mo.Key(matchID)
		out := outs[i]
		record := func() error { return r.Studio.Record(ctx, m, mo, clips, out) }
		if isBatch {
			record = func() error {
				if _, err := os.Stat(out); err != nil {
					return errors.New("o lance não saiu da gravação")
				}
				return nil
			}
		}
		if err := record(); err != nil {
			failed = fmt.Errorf("gravando %s: %w", mo.Title, err)
			r.logf("%v", failed)
			if ctx.Err() != nil {
				return failed
			}
			continue
		}
		meta := bnfapi.Meta{Key: key, Steam64: mo.Steam64, Title: mo.Title, Map: m.Map, Feature: feature[key]}
		if slices.Contains(meta.Feature, "mvp") {
			meta.Stats = mvpLine.String()
		}
		if !res.MatchTime.IsZero() {
			meta.PlayedAt = res.MatchTime
		}
		_, url, dup, err := r.Site.Upload(ctx, meta, out)
		if err != nil {
			failed = fmt.Errorf("mandando %s: %w", mo.Title, err)
			r.logf("%v", failed)
			continue // fica o mp4 no disco; na próxima tentativa grava de novo
		}
		os.Remove(out)
		r.State.Clip(key, url)
		r.uploaded++
		if dup {
			r.logf("%s: %s já estava no site", mo.Name, mo.Title)
		} else {
			r.logf("%s: %s no site %s", mo.Name, mo.Title, url)
		}
	}
	return failed
}

func parseFile(path string, pack map[string]bool) (highlight.Match, error) {
	f, err := os.Open(path)
	if err != nil {
		return highlight.Match{}, err
	}
	defer f.Close()
	return highlight.Parse(f, pack)
}

// prune apaga as demos mais velhas além de KeepDemos (cada uma tem centenas de MB).
func (r *Runner) prune(dir string) {
	keep := r.KeepDemos
	if keep <= 0 {
		keep = 20
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.dem"))
	if len(files) <= keep {
		return
	}
	type f struct {
		path string
		mod  time.Time
	}
	var all []f
	for _, p := range files {
		if st, err := os.Stat(p); err == nil {
			all = append(all, f{p, st.ModTime()})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].mod.After(all[j].mod) })
	for _, x := range all[min(keep, len(all)):] {
		os.Remove(x.path)
	}
}

var safeName = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
