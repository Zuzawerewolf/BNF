package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/demo"
	"github.com/Zuzawerewolf/BNF/clipper/internal/gc"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

// Lances pedidos pela bot. Depois de ler a demo, o gravador manda ao site o catálogo inteiro
// da partida (todos os lances e os vacilos, highlight.Catalog). A matilha escolhe um pela bot,
// o site devolve o pedido em /players e o gravador grava só aquele lance, na frente da fila.

// Etapas da barra de progresso.
const (
	StageDownload = "baixando"
	StageRead     = "lendo"
	StageOpen     = "abrindo"
	StageRecord   = "gravando"
	StageSend     = "enviando"
)

// renderTries é quantas vezes tentar um lance pedido antes de avisar que não deu.
const renderTries = 3

// CatalogSite é a parte opcional da API do site para os lances pedidos.
type CatalogSite interface {
	SendCatalog(ctx context.Context, cat bnfapi.Catalog) error
	RenderFailed(ctx context.Context, key, reason string) error
}

// errNoMoment: o lance pedido não está no catálogo desta demo (chave velha ou demo trocada).
var errNoMoment = errors.New("esse lance não está na demo")

func (r *Runner) setJob(p *bnfapi.Progress) {
	r.jobMu.Lock()
	r.job = p
	r.jobMu.Unlock()
}

// stage troca a etapa da barra e manda o quadro na hora. No backlog não tem barra: ninguém pediu.
func (r *Runner) stage(ctx context.Context, key, code, stage string, pct float64) {
	if r.quiet {
		return
	}
	r.setJob(&bnfapi.Progress{Key: key, Code: code, Stage: stage, Pct: pct})
	r.report(ctx)
}

// ticking anda a barra de from a to durante a gravação, pelo tempo esperado, e manda o quadro a
// cada poucos segundos. Para em 97% do trecho até a gravação acabar de verdade.
func (r *Runner) ticking(ctx context.Context, key, code string, from, to float64, expect time.Duration) (stop func()) {
	r.stage(ctx, key, code, StageRecord, from)
	if expect <= 0 || r.Report == nil || r.quiet {
		return func() {}
	}
	start := time.Now()
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(4 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				f := min(float64(time.Since(start))/float64(expect), 0.97)
				r.setJob(&bnfapi.Progress{Key: key, Code: code, Stage: StageRecord, Pct: from + (to-from)*f})
				r.report(ctx)
			}
		}
	}()
	var once bool
	return func() {
		if !once {
			once = true
			close(done)
		}
	}
}

// fetchDemo garante a demo da partida no disco e devolve o caminho e o id da partida (o que vai
// nas chaves dos lances).
func (r *Runner) fetchDemo(ctx context.Context, code, key string) (path, matchID string, res gc.Result, err error) {
	demos := filepath.Join(r.Work, "demos")
	matchID = code
	if r.Get != nil {
		path = filepath.Join(demos, code+".dem")
		if _, err := os.Stat(path); err == nil {
			return path, matchID, res, nil
		}
		r.stage(ctx, key, code, StageDownload, 5)
		if err := os.MkdirAll(demos, 0o755); err != nil {
			return "", "", res, err
		}
		if err := r.Get(ctx, code, path); err != nil {
			return "", "", res, err
		}
		r.prune(demos)
		return path, matchID, res, nil
	}
	res, err = r.GC.Resolve(ctx, code)
	if err != nil {
		return "", "", res, err
	}
	if res.MatchID != "" && res.MatchID != "0" {
		matchID = res.MatchID
	}
	path = filepath.Join(demos, matchID+".dem")
	if _, err := os.Stat(path); err == nil {
		return path, matchID, res, nil
	}
	r.stage(ctx, key, code, StageDownload, 5)
	r.logf("%s: baixando %s", code, res.URL)
	if err := r.Fetch.Fetch(ctx, res.URL, path); err != nil {
		return "", "", res, err
	}
	r.prune(demos)
	return path, matchID, res, nil
}

// sendCatalog manda ao site a lista inteira de lances da partida.
func (r *Runner) sendCatalog(ctx context.Context, code, matchID string, m highlight.Match, in map[string]bool, pack map[string]string, played time.Time) {
	cs, ok := r.Site.(CatalogSite)
	if !ok {
		return
	}
	opts := r.Options
	if opts == (highlight.Options{}) {
		opts = highlight.Defaults()
	}
	cat := bnfapi.Catalog{Match: matchID, Code: code, Map: m.Map, PlayedAt: played, Rounds: len(m.Rounds),
		Players: len(m.Names), Pack: []string{}, Moments: []bnfapi.CatalogMoment{}}
	for id := range m.Names {
		if in[id] {
			cat.Pack = append(cat.Pack, id)
		}
	}
	for _, mo := range highlight.Catalog(m, in, opts) {
		cat.Moments = append(cat.Moments, bnfapi.CatalogMoment{Key: mo.Key(matchID), Steam64: mo.Steam64, Round: mo.Round,
			Title: mo.Title, Tags: mo.Tags, Kind: mo.Kind, Kills: killsOf(mo), Score: mo.Score, Secs: mo.Seconds(m.TickRate)})
	}
	if err := cs.SendCatalog(ctx, cat); err != nil {
		r.logf("%s: mandando o catálogo: %v", code, err)
		return
	}
	r.State.Catalog(matchID, r.now())
	r.logf("%s: catálogo com %d lances no site", code, len(cat.Moments))
}

func killsOf(mo highlight.Moment) int {
	if mo.Kind == highlight.KindFail {
		return 0
	}
	return len(mo.Kills)
}

// BackfillCatalogs manda o catálogo das demos que já estão no disco e ainda não têm.
func (r *Runner) BackfillCatalogs(ctx context.Context, pack map[string]string) {
	if _, ok := r.Site.(CatalogSite); !ok || len(pack) == 0 {
		return
	}
	files, _ := filepath.Glob(filepath.Join(r.Work, "demos", "*.dem"))
	in := map[string]bool{}
	for id := range pack {
		in[id] = true
	}
	parse := r.Parse
	if parse == nil {
		parse = parseFile
	}
	for _, f := range files {
		if ctx.Err() != nil {
			return
		}
		id := strings.TrimSuffix(filepath.Base(f), ".dem")
		if !shareCode.MatchString(id) || r.State.HasCatalog(id) {
			continue
		}
		m, err := parse(f, in)
		if err != nil {
			r.logf("%s: lendo para o catálogo: %v", id, err)
			continue
		}
		var played time.Time
		if st, err := os.Stat(f); err == nil {
			// A demo chega uns minutos depois de a partida acabar; a partida durou uns 40.
			played = st.ModTime().Add(-45 * time.Minute)
		}
		r.sendCatalog(ctx, id, id, m, in, pack, played)
	}
}

// setRenders guarda os pedidos que o site mandou e esquece os resolvidos que ele já tirou.
func (r *Runner) setRenders(list []bnfapi.Render) {
	r.renders = nil
	seen := map[string]bool{}
	for _, q := range list {
		if !shareCode.MatchString(q.Code) || q.Key == "" || seen[q.Key] {
			continue
		}
		seen[q.Key] = true
		r.renders = append(r.renders, q)
	}
	for k := range r.gone {
		if !seen[k] {
			delete(r.gone, k)
		}
	}
}

// drainRenders grava os lances pedidos enquanto a máquina estiver livre. Diz se usou a tela.
func (r *Runner) drainRenders(ctx context.Context, pack map[string]string) bool {
	used := false
	for _, q := range r.renders {
		if ctx.Err() != nil || pack == nil || r.gone[q.Key] {
			continue
		}
		if r.busy(ctx) {
			break
		}
		used = true
		err := r.Render(ctx, q, pack)
		if err == nil {
			r.markGone(q.Key)
			continue
		}
		if ctx.Err() != nil || errors.Is(err, ErrBusy) {
			break
		}
		if r.tried == nil {
			r.tried = map[string]int{}
		}
		r.tried[q.Key]++
		final := errors.Is(err, errNoMoment) || errors.Is(err, gc.ErrNoDemo) || errors.Is(err, demo.ErrGone) || r.tried[q.Key] >= renderTries
		r.logf("lance pedido %s: %v", q.Key, err)
		if !final {
			continue
		}
		r.markGone(q.Key)
		if cs, ok := r.Site.(CatalogSite); ok {
			if ferr := cs.RenderFailed(ctx, q.Key, failText(err)); ferr != nil {
				r.logf("avisando o site do lance que falhou: %v", ferr)
			}
		}
	}
	return used
}

func (r *Runner) markGone(key string) {
	if r.gone == nil {
		r.gone = map[string]bool{}
	}
	r.gone[key] = true
}

// failText é o motivo, em português de gente, que a bot mostra para quem pediu.
func failText(err error) string {
	switch {
	case errors.Is(err, errNoMoment):
		return "não achei esse lance na demo"
	case errors.Is(err, gc.ErrNoDemo), errors.Is(err, demo.ErrGone):
		return "a Valve já apagou a demo dessa partida"
	}
	return "a gravação falhou três vezes"
}

// Render grava um lance pedido e manda para o site. Se o backlog já gravou o lance, só manda.
func (r *Runner) Render(ctx context.Context, q bnfapi.Render, pack map[string]string) error {
	start := r.now()
	defer func() {
		r.setJob(nil)
		r.report(ctx)
	}()
	if out, meta, ok := r.ready(q.Key); ok {
		r.stage(ctx, q.Key, q.Code, StageSend, 94)
		meta.Request = true
		_, url, _, err := r.Site.Upload(ctx, meta, out)
		if err != nil {
			return fmt.Errorf("mandando %s: %w", meta.Title, err)
		}
		r.dropReady(q.Key)
		r.State.Clip(q.Key, url)
		r.logf("lance pedido %s já estava gravado, no site %s", meta.Title, url)
		return nil
	}
	out, meta, err := r.renderFile(ctx, q, pack)
	if err != nil {
		return err
	}
	r.stage(ctx, q.Key, q.Code, StageSend, 94)
	meta.Request = true
	_, url, _, err := r.Site.Upload(ctx, meta, out)
	if err != nil {
		return fmt.Errorf("mandando %s: %w", meta.Title, err)
	}
	os.Remove(out)
	r.State.Clip(q.Key, url)
	r.State.Render(r.now().Sub(start))
	r.logf("lance pedido %s no site %s", meta.Title, url)
	return nil
}

// renderFile grava o lance q e devolve o vídeo e os dados para o site, sem mandar.
func (r *Runner) renderFile(ctx context.Context, q bnfapi.Render, pack map[string]string) (string, bnfapi.Meta, error) {
	r.stage(ctx, q.Key, q.Code, StageDownload, 2)
	path, matchID := "", q.Match
	var res gc.Result
	if q.Match != "" {
		if p := filepath.Join(r.Work, "demos", q.Match+".dem"); fileExists(p) {
			path = p
		}
	}
	if path == "" {
		var err error
		if path, matchID, res, err = r.fetchDemo(ctx, q.Code, q.Key); err != nil {
			return "", bnfapi.Meta{}, err
		}
	}
	r.stage(ctx, q.Key, q.Code, StageRead, 20)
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
		return "", bnfapi.Meta{}, err
	}
	opts := r.Options
	if opts == (highlight.Options{}) {
		opts = highlight.Defaults()
	}
	var mo highlight.Moment
	found := false
	for _, c := range highlight.Catalog(m, in, opts) {
		if c.Key(matchID) == q.Key {
			mo, found = c, true
			break
		}
	}
	if !found {
		return "", bnfapi.Meta{}, errNoMoment
	}
	if name := pack[mo.Steam64]; name != "" {
		mo.Name = name
	}
	if r.busy(ctx) {
		return "", bnfapi.Meta{}, ErrBusy
	}
	r.stage(ctx, q.Key, q.Code, StageOpen, 25)
	if err := r.Studio.Load(ctx, path, matchID); err != nil {
		return "", bnfapi.Meta{}, fmt.Errorf("abrindo a demo no jogo: %w", err)
	}
	clips := filepath.Join(r.Work, "clips")
	if err := os.MkdirAll(clips, 0o755); err != nil {
		return "", bnfapi.Meta{}, err
	}
	out := filepath.Join(clips, safeName.ReplaceAllString(q.Key, "_")+".mp4")
	os.Remove(out)
	expect := time.Duration(float64(r.State.RenderAvg()) * 0.8)
	stop := r.ticking(ctx, q.Key, q.Code, 30, 92, expect)
	if batch, ok := r.Studio.(Batch); ok {
		err = batch.RecordAll(ctx, m, []highlight.Moment{mo}, []string{out})
		if err == nil && !fileExists(out) {
			err = errors.New("o lance não saiu da gravação")
		}
	} else {
		err = r.Studio.Record(ctx, m, mo, clips, out)
	}
	stop()
	if err != nil {
		os.Remove(out)
		if r.busy(ctx) {
			return "", bnfapi.Meta{}, ErrBusy
		}
		return "", bnfapi.Meta{}, fmt.Errorf("gravando %s: %w", mo.Title, err)
	}
	meta := bnfapi.Meta{Key: q.Key, Steam64: mo.Steam64, Title: mo.Title, Map: m.Map}
	if !res.MatchTime.IsZero() {
		meta.PlayedAt = res.MatchTime
	}
	return out, meta, nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// waitRenders espera a próxima busca de partida, mas pergunta ao site a cada 20 s se alguém
// pediu um lance: o pedido não fica esperando os 2 minutos da Steam.
func (r *Runner) waitRenders(ctx context.Context, poll time.Duration) error {
	deadline := time.NewTimer(poll)
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return nil
		case <-tick.C:
			if r.pack == nil {
				continue
			}
			ps, err := r.Site.Players(ctx)
			if err != nil {
				continue
			}
			r.setRenders(ps.Renders)
			pending := false
			for _, q := range r.renders {
				if !r.gone[q.Key] {
					pending = true
				}
			}
			if pending && !r.busy(ctx) {
				if r.drainRenders(ctx, r.pack) && r.Release != nil && r.State.Len() == 0 {
					r.Release()
				}
				r.report(ctx)
			}
		}
	}
}
