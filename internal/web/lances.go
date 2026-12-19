package web

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// A página /lances mostra todo lance das últimas partidas que o gravador leu. Pedir é pela bot
// (/lances no Telegram ou no Discord); aqui a matilha vê o que já está gravado e a barra de
// quem está na fila, que o clip.js atualiza lendo /api/lances.

// MatchOf acha a partida do Leetify que é a da demo: mesmo mapa, perto da hora, com alguém da
// matilha em comum. Dá o modo e o placar.
func MatchOf(c clipper.Catalog, v *stats.View) *stats.MatchInfo {
	if v == nil {
		return nil
	}
	var best *stats.MatchInfo
	bestGap := 4 * time.Hour
	for _, mi := range v.Matches {
		if mi == nil || mi.Map != c.Map {
			continue
		}
		gap := mi.At.Sub(c.When())
		if gap < 0 {
			gap = -gap
		}
		if gap >= bestGap {
			continue
		}
		shared := len(c.Pack) == 0
		for _, id := range mi.Players {
			if slices.Contains(c.Pack, id) {
				shared = true
				break
			}
		}
		if shared {
			best, bestGap = mi, gap
		}
	}
	return best
}

// CatalogLabel é a partida numa linha: mapa, modo, placar e quando.
func CatalogLabel(c clipper.Catalog, v *stats.View) string {
	parts := []string{MapName(c.Map)}
	mi := MatchOf(c, v)
	switch {
	case c.Wingman():
		parts = append(parts, "Parceiros")
	case mi != nil && mi.DataSource != "":
		parts = append(parts, DataSourceLabel(mi.DataSource))
	}
	if mi != nil && mi.MyScore+mi.TheirScore > 0 {
		parts = append(parts, fmt.Sprintf("%d–%d", mi.MyScore, mi.TheirScore))
	}
	when := c.When()
	if mi != nil {
		when = mi.At
	}
	if !when.IsZero() {
		parts = append(parts, when.In(brt).Format("02/01 15:04"))
	}
	return strings.Join(parts, " · ")
}

// ShortTitle tira o mapa do começo do título, quando ele já aparece em volta.
func ShortTitle(title, gameMap string) string {
	name := MapName(gameMap)
	for _, p := range []string{name + " ", strings.ReplaceAll(name, " ", "") + " "} {
		if t, ok := strings.CutPrefix(title, p); ok && t != "" {
			return t
		}
	}
	return title
}

type lanceMatch struct {
	Match   string // código da partida, para a âncora #l-<código>
	Label   string
	Pack    []string
	Moments []lanceItem
}

type lanceItem struct {
	Key, Who, Title string
	Round           int
	Fail            bool
	Clip            string // /clipe/<id>, se já está gravado
	Wait            bool
}

// lancesPerMatch é quantos lances cada partida mostra (os de maior nota), e lancesMatches
// quantas partidas a página mostra.
const (
	lancesPerMatch = 12
	lancesMatches  = 8
)

func (s *Site) lancesData(v *stats.View) []lanceMatch {
	if s.Board == nil {
		return nil
	}
	waiting := map[string]bool{}
	for _, r := range s.Board.Pending() {
		waiting[r.Key] = true
	}
	who := func(id string) string {
		if v != nil {
			if p := v.ByID[id]; p != nil {
				return p.Name
			}
		}
		return "alguém"
	}
	var out []lanceMatch
	for _, c := range s.Board.Catalogs() {
		if len(c.Moments) == 0 {
			continue
		}
		lm := lanceMatch{Match: c.Match, Label: CatalogLabel(c, v)}
		for _, id := range c.Pack {
			lm.Pack = append(lm.Pack, who(id))
		}
		ms := slices.Clone(c.Moments)
		slices.SortStableFunc(ms, func(a, b clipper.Moment) int { return cmp.Compare(b.Score, a.Score) })
		for _, m := range ms[:min(len(ms), lancesPerMatch)] {
			it := lanceItem{Key: m.Key, Who: who(m.Steam64), Title: ShortTitle(m.Title, c.Map), Round: m.Round, Fail: m.Fail(), Wait: waiting[m.Key]}
			if s.Subs != nil {
				if clip, ok := s.Subs.ByKey(m.Key); ok {
					it.Clip, it.Wait = "/clipe/"+clip.ID, false
				}
			}
			lm.Moments = append(lm.Moments, it)
		}
		out = append(out, lm)
		if len(out) == lancesMatches {
			break
		}
	}
	return out
}

func (s *Site) serveLances(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	v := withLatest(s.view.Load())
	d := pageData{V: v, Now: time.Now().UTC(), CSS: s.cssPath, JS: s.jsPath, BaseURL: s.BaseURL, Bot: s.Bot}
	d.Path, d.Nav, d.Title = "/lances", "clips", "Lances das partidas"
	d.Desc = "Todo lance das últimas partidas da matilha, lido da demo pelo gravador da BNF."
	d.Lances = s.lancesData(v)
	body, err := s.render("lances", d)
	if err != nil {
		s.Log.Error("template dos lances", "err", err)
		http.Error(w, "erro interno", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

// lanceJob é a barra de um lance na fila, para o clip.js.
type lanceJob struct {
	Key   string `json:"key"`
	Pos   int    `json:"pos"`
	Stage string `json:"stage,omitempty"`
	Pct   int    `json:"pct"`
	Mins  int    `json:"mins"`
	Note  string `json:"note,omitempty"`
}

// serveLancesAPI é a fila de lances pedidos com a barra de cada um, e os que acabaram de ficar
// prontos (com o link), para a página trocar a barra pelo vídeo sem recarregar.
func (s *Site) serveLancesAPI(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	out := struct {
		Jobs []lanceJob        `json:"jobs"`
		Done map[string]string `json:"done"`
	}{Jobs: []lanceJob{}, Done: map[string]string{}}
	if s.Board != nil {
		st, _ := s.Board.Status()
		pending := s.Board.Pending()
		off := st.At.IsZero() || time.Since(st.At) > 15*time.Minute
		for _, q := range pending {
			pos, job, eta := st.RenderWait(pending, q.Key)
			j := lanceJob{Key: q.Key, Pos: pos, Mins: max(1, int(eta.Round(time.Minute)/time.Minute))}
			switch {
			case off:
				j.Note = "o gravador tá desligado agora"
			case job != nil:
				j.Stage, j.Pct = clipper.CleanStage(job.Stage), int(job.Pct)
			case st.Busy != "":
				j.Note = "a máquina do gravador tá em uso"
			}
			out.Jobs = append(out.Jobs, j)
		}
		cut := time.Now().Add(-10 * time.Minute)
		for _, q := range s.Board.Renders() {
			if q.State == clipper.RenderDone && q.Clip != "" && q.Done.After(cut) {
				out.Done[q.Key] = "/clipe/" + q.Clip
			}
		}
	}
	json.NewEncoder(w).Encode(out)
}
