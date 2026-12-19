package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Zuzawerewolf/BNF/clipper/internal/bnfapi"
	"github.com/Zuzawerewolf/BNF/clipper/internal/highlight"
)

// O backlog: com a máquina livre, sem partida na fila e sem lance pedido, o gravador vai
// gravando de antemão os lances das demos que estão no disco e guarda em prontos/, sem mandar ao
// site (lá ocupariam o espaço dos clipes de verdade). Quando alguém pede um deles pela bot, o
// gravador só sobe o arquivo: chega em segundos em vez de minutos. Vai da partida mais nova
// para a mais velha e, dentro dela, do lance de maior nota para o menor. Para quando prontos/
// passa de BacklogMax ou o disco fica com menos de BacklogFree livre.

// backTries é quantas vezes tentar um lance do backlog antes de deixar ele de lado.
const backTries = 2

type backItem struct {
	key, code string
	score     float64
	at        int64 // quando a demo chegou (unix), para a partida mais nova ir primeiro
}

func (r *Runner) readyDir() string { return filepath.Join(r.Work, "prontos") }

func (r *Runner) readyPath(key string) string {
	return filepath.Join(r.readyDir(), safeName.ReplaceAllString(key, "_"))
}

// ready devolve o vídeo e os dados de um lance que o backlog já gravou.
func (r *Runner) ready(key string) (string, bnfapi.Meta, bool) {
	p := r.readyPath(key)
	raw, err := os.ReadFile(p + ".json")
	if err != nil || !fileExists(p+".mp4") {
		return "", bnfapi.Meta{}, false
	}
	var meta bnfapi.Meta
	if json.Unmarshal(raw, &meta) != nil || meta.Key != key {
		return "", bnfapi.Meta{}, false
	}
	return p + ".mp4", meta, true
}

func (r *Runner) dropReady(key string) {
	p := r.readyPath(key)
	os.Remove(p + ".mp4")
	os.Remove(p + ".json")
}

// pruneReady apaga de prontos/ os lances de demos que já saíram do disco: eles não seriam
// gravados de novo, então liberar o espaço não faz o backlog andar em círculo.
func (r *Runner) pruneReady() {
	files, _ := filepath.Glob(filepath.Join(r.readyDir(), "*.json"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		var meta bnfapi.Meta
		if err != nil || json.Unmarshal(raw, &meta) != nil {
			continue
		}
		code, _, _ := strings.Cut(meta.Key, ":")
		if !fileExists(filepath.Join(r.Work, "demos", code+".dem")) {
			r.dropReady(meta.Key)
		}
	}
}

// readySize é quanto prontos/ ocupa.
func (r *Runner) readySize() int64 {
	var n int64
	files, _ := filepath.Glob(filepath.Join(r.readyDir(), "*"))
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			n += st.Size()
		}
	}
	return n
}

// diskFree é o espaço livre no disco da pasta de trabalho (-1 se não deu para ver).
func diskFree(dir string) int64 {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

// backlogList monta (ou reaproveita) a lista de lances das demos do disco que ainda não viraram
// clipe nem estão prontos.
func (r *Runner) backlogList(in map[string]bool) []backItem {
	files, _ := filepath.Glob(filepath.Join(r.Work, "demos", "*.dem"))
	var sig strings.Builder
	type demoFile struct {
		path, code string
		at         int64
	}
	var demos []demoFile
	for _, f := range files {
		code := strings.TrimSuffix(filepath.Base(f), ".dem")
		st, err := os.Stat(f)
		if err != nil || !shareCode.MatchString(code) {
			continue
		}
		demos = append(demos, demoFile{f, code, st.ModTime().Unix()})
		sig.WriteString(code + ";")
	}
	if sig.String() != r.backSig {
		r.backSig, r.back = sig.String(), nil
		parse := r.Parse
		if parse == nil {
			parse = parseFile
		}
		opts := r.Options
		if opts == (highlight.Options{}) {
			opts = highlight.Defaults()
		}
		for _, d := range demos {
			m, err := parse(d.path, in)
			if err != nil {
				r.logf("%s: lendo para o backlog: %v", d.code, err)
				continue
			}
			for _, mo := range highlight.Catalog(m, in, opts) {
				r.back = append(r.back, backItem{key: mo.Key(d.code), code: d.code, score: mo.Score, at: d.at})
			}
		}
		slices.SortStableFunc(r.back, func(a, b backItem) int {
			return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(b.score, a.score))
		})
	}
	var out []backItem
	for _, it := range r.back {
		if r.State.HasClip(it.key) {
			r.dropReady(it.key) // já foi para o site de outro jeito
			continue
		}
		if _, _, ok := r.ready(it.key); ok || r.backBad[it.key] >= backTries {
			continue
		}
		out = append(out, it)
	}
	return out
}

// Backlog grava o próximo lance do backlog. Diz se gravou um (aí vale olhar a fila de novo antes
// do próximo).
func (r *Runner) Backlog(ctx context.Context, pack map[string]string) bool {
	if r.BacklogMax <= 0 || ctx.Err() != nil || r.busy(ctx) {
		return false
	}
	minFree := cmp.Or(r.BacklogFree, 20<<30)
	if r.readySize() >= r.BacklogMax {
		r.pruneReady()
		if r.readySize() >= r.BacklogMax {
			return false
		}
	}
	if free := diskFree(r.Work); free >= 0 && free < minFree {
		return false
	}
	in := map[string]bool{}
	for id := range pack {
		in[id] = true
	}
	list := r.backlogList(in)
	if len(list) == 0 {
		return false
	}
	it := list[0]
	if err := os.MkdirAll(r.readyDir(), 0o755); err != nil {
		return false
	}
	r.quiet = true
	out, meta, err := r.renderFile(ctx, bnfapi.Render{Key: it.key, Code: it.code, Match: it.code}, pack)
	r.quiet = false
	r.setJob(nil)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, ErrBusy) {
			return false
		}
		if r.backBad == nil {
			r.backBad = map[string]int{}
		}
		r.backBad[it.key]++
		r.logf("backlog %s: %v", it.key, err)
		return true
	}
	p := r.readyPath(it.key)
	raw, _ := json.Marshal(meta)
	if err := os.Rename(out, p+".mp4"); err != nil {
		os.Remove(out)
		r.logf("backlog %s: guardando: %v", it.key, err)
		return true
	}
	if err := os.WriteFile(p+".json", raw, 0o644); err != nil {
		r.dropReady(it.key)
		return true
	}
	r.logf("backlog: %s pronto (%d na lista, prontos/ com %d MB)", meta.Title, len(list)-1, r.readySize()>>20)
	return true
}
