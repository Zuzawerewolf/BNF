package web

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// A página /partidas lista as partidas da matilha com filtros (quem jogou, modo, mapa,
// resultado, período) e ordem (recentes, melhor nota, mais kills, mais apertadas). A página sai
// pronta do servidor com os dados de cada partida em atributos data-; o filtro roda no navegador
// (clip.js), sem ida ao servidor.

// partidasMax é quantas partidas a página carrega (as mais novas).
const partidasMax = 300

type partidaRow struct {
	stats.FeedItem
	Mode   string // rótulo do modo
	Pack   string // ids de quem da matilha jogou, separados por espaço
	Best   string // maior nota da matilha na partida, para ordenar
	Kills  int    // mais kills de alguém da matilha
	Big    string // "ace", "4k" ou vazio
	Lances string // código da partida em /lances, se o gravador leu a demo
}

type partidaOpt struct{ Value, Label string }

type partidasPage struct {
	Rows    []partidaRow
	Players []partidaOpt
	Modes   []partidaOpt
	Maps    []partidaOpt
}

func (s *Site) partidasData(v *stats.View) partidasPage {
	var pg partidasPage
	if v == nil {
		return pg
	}
	lances := map[string]string{} // id do Leetify -> código da partida no catálogo
	if s.Board != nil {
		n := 0
		for _, c := range s.Board.Catalogs() {
			if len(c.Moments) == 0 {
				continue
			}
			if mi := MatchOf(c, v); mi != nil {
				lances[mi.ID] = c.Match
			}
			if n++; n == lancesMatches {
				break
			}
		}
	}
	seen := map[string]bool{}
	players, modes, maps := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, it := range v.Feed {
		if len(pg.Rows) == partidasMax {
			break
		}
		k := it.MatchID + "/" + strconv.Itoa(it.MyScore) + "-" + strconv.Itoa(it.TheirScore)
		if seen[k] {
			continue
		}
		seen[k] = true
		r := partidaRow{FeedItem: it, Mode: DataSourceLabel(it.DataSource), Lances: lances[it.MatchID]}
		best := -1000.0
		var ids []string
		for _, p := range it.Players {
			ids = append(ids, p.ID)
			players[p.ID] = true
			if p.Rating != nil && *p.Rating > best {
				best = *p.Rating
			}
			r.Kills = max(r.Kills, p.Kills)
			switch {
			case p.Multi5k > 0:
				r.Big = "ace"
			case p.Multi4k > 0 && r.Big == "":
				r.Big = "4k"
			}
		}
		r.Pack = strings.Join(ids, " ")
		r.Best = strconv.FormatFloat(best, 'f', 3, 64)
		modes[it.DataSource] = true
		maps[it.Map] = true
		pg.Rows = append(pg.Rows, r)
	}
	for id := range players {
		if p := v.ByID[id]; p != nil {
			pg.Players = append(pg.Players, partidaOpt{id, p.Name})
		}
	}
	for m := range modes {
		pg.Modes = append(pg.Modes, partidaOpt{m, DataSourceLabel(m)})
	}
	for m := range maps {
		pg.Maps = append(pg.Maps, partidaOpt{m, MapName(m)})
	}
	byLabel := func(a, b partidaOpt) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.Value, b.Value))
	}
	slices.SortFunc(pg.Players, byLabel)
	slices.SortFunc(pg.Modes, byLabel)
	slices.SortFunc(pg.Maps, byLabel)
	return pg
}
