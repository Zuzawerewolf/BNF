// Package runner é o laço do gravador: procura partidas novas da matilha, baixa a demo, acha os
// lances, grava e manda para o site.
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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

type Runner struct {
	Site    Site
	Steam   Steam
	GC      Resolver
	Fetch   Fetcher
	Studio  Studio
	State   *State
	Work    string // pasta de trabalho (demos e vídeos)
	Options highlight.Options
	// Poll é o intervalo entre as buscas de partida nova (padrão 2 min).
	Poll time.Duration
	// MaxTries é quantas vezes tentar uma partida antes de desistir (padrão 6).
	MaxTries int
	// KeepDemos é quantas demos guardar no disco (padrão 3).
	KeepDemos int
	// Parse lê a demo (troca nos testes).
	Parse func(path string, pack map[string]bool) (highlight.Match, error)
	Log   func(format string, args ...any)
	Now   func() time.Time
}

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
		for ctx.Err() == nil {
			job, ok := r.State.Ready(r.now())
			if !ok {
				break
			}
			if pack == nil {
				break // sem a matilha não dá para saber de quem gravar
			}
			r.Process(ctx, job, pack)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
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
	for _, p := range ps.Players {
		pack[p.Steam64] = p.Name
		known := p.Known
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

// Process grava uma partida da fila.
func (r *Runner) Process(ctx context.Context, job Job, pack map[string]string) {
	err := r.process(ctx, job, pack)
	switch {
	case err == nil:
		r.State.Finish(job.Code, r.now())
	case ctx.Err() != nil:
	case errors.Is(err, gc.ErrNoDemo), errors.Is(err, demo.ErrGone) && job.Tries >= 2:
		r.logf("%s: sem demo, pulando: %v", job.Code, err)
		r.State.Finish(job.Code, r.now())
	default:
		max := r.MaxTries
		if max <= 0 {
			max = 6
		}
		gaveUp, _ := r.State.Fail(job.Code, err, r.now(), max)
		if gaveUp {
			r.logf("%s: desisti depois de %d tentativas: %v", job.Code, max, err)
		} else {
			r.logf("%s: %v (tento de novo mais tarde)", job.Code, err)
		}
	}
}

func (r *Runner) process(ctx context.Context, job Job, pack map[string]string) error {
	res, err := r.GC.Resolve(ctx, job.Code)
	if err != nil {
		return err
	}
	matchID := res.MatchID
	if matchID == "" || matchID == "0" {
		matchID = job.Code
	}
	demos := filepath.Join(r.Work, "demos")
	path := filepath.Join(demos, matchID+".dem")
	if _, err := os.Stat(path); err != nil {
		r.logf("%s: baixando %s", job.Code, res.URL)
		if err := r.Fetch.Fetch(ctx, res.URL, path); err != nil {
			return err
		}
		r.prune(demos)
	}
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
	if err := r.Studio.Load(ctx, path, matchID); err != nil {
		return fmt.Errorf("abrindo a demo no jogo: %w", err)
	}
	clips := filepath.Join(r.Work, "clips")
	if err := os.MkdirAll(clips, 0o755); err != nil {
		return err
	}
	var failed error
	for _, mo := range todo {
		key := mo.Key(matchID)
		out := filepath.Join(clips, safeName.ReplaceAllString(key, "_")+".mp4")
		if err := r.Studio.Record(ctx, m, mo, clips, out); err != nil {
			failed = fmt.Errorf("gravando %s: %w", mo.Title, err)
			r.logf("%v", failed)
			if ctx.Err() != nil {
				return failed
			}
			continue
		}
		meta := bnfapi.Meta{Key: key, Steam64: mo.Steam64, Title: mo.Title, Map: m.Map}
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
		keep = 3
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
