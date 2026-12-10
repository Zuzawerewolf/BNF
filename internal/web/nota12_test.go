package web

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Regra: quem está com punição ou bônus temporário tem o selo ao lado do nome, com o que falta,
// no rank da Nota do Grupo em /ranks e no perfil. A home (pódio da Nota do Grupo e "A matilha toda")
// não mostra selo nenhum. O bônus permanente não tem selo, e o card da nota do perfil não detalha os ajustes.
func TestNota12Badges(t *testing.T) {
	w := fake.New(now)
	w.AddGame(now, fake.Game{ID: "ruim", Map: "de_nuke", Source: "matchmaking", Ago: 50 * time.Minute, Mine: 5, Them: 13, Team: []int{2}, Kills: map[int]int{2: 1}})
	w.AddGame(now, fake.Game{ID: "depois", Map: "de_nuke", Source: "matchmaking", Ago: 40 * time.Minute, Mine: 13, Them: 5, Team: []int{2}, Kills: map[int]int{2: 20}})
	snap := w.Snapshot(now)
	snap.Rating4 = map[string]store.Rating4{fake.ID(1): {At: time.Date(2026, 3, 12, 15, 0, 0, 0, time.UTC), Value: 4.12, Match: "x"}}
	s, v := siteFrom(t, snap)
	bravo := v.ByID[fake.ID(2)]
	if bravo.Score.Punish == nil || bravo.Score.Punish.Left != stats.PunishMatches-1 {
		t.Fatalf("Bravo devia estar punido com %d partidas pela frente: %+v", stats.PunishMatches-1, bravo.Score.Punish)
	}
	punish := fmt.Sprintf(`<span class="nadj-s">−5</span> · <span class="nadj-s">faltam %d partidas</span>`, stats.PunishMatches-1)
	top := fmt.Sprintf(`<span class="nadj-s">enquanto estiver no TOP %d</span>`, stats.RankTopN)
	bravoLink := `href="/player/` + fake.ID(2) + `"`

	home := get(s, "GET", "/").Body.String()
	if strings.Contains(home, `class="nadjs"`) || strings.Contains(home, "Punição temporária") || strings.Contains(home, top) {
		t.Error("a home não pode mostrar selo de bônus ou punição")
	}
	list := between(t, home, `aria-labelledby="h-todos"`, "</section>")
	if !strings.Contains(list, bravoLink) {
		t.Error("o Bravo punido devia continuar na lista da home, só sem o selo")
	}

	ranks := get(s, "GET", "/ranks").Body.String()
	nota := between(t, ranks, `id="nota"`, "</section>")
	if !strings.Contains(between(t, nota, bravoLink, "</a>"), punish) || !strings.Contains(nota, top) {
		t.Error("rank da Nota do Grupo sem os selos")
	}
	if n, m := strings.Count(ranks, `class="nadjs"`), strings.Count(nota, `class="nadjs"`); n != m {
		t.Errorf("selo fora do rank da Nota do Grupo: %d no total, %d nele", n, m)
	}

	prof := get(s, "GET", "/player/"+fake.ID(2)).Body.String()
	if !strings.Contains(between(t, prof, "<h1>", "</p>"), punish) {
		t.Error("perfil do Bravo sem o selo da punição")
	}
	alfa := get(s, "GET", "/player/"+fake.ID(1)).Body.String()
	for _, body := range []string{prof, alfa} {
		card := between(t, body, `<span class="k">Nota do Grupo`, "</div>")
		if strings.Contains(card, "nadj-why") || strings.Contains(card, "punição") || strings.Contains(card, "permanente") || strings.Contains(card, "Sem esses ajustes") {
			t.Errorf("o card Nota do Grupo do perfil não detalha bônus nem punição: %s", card)
		}
	}
	if strings.Contains(between(t, alfa, "<h1>", "</p>"), "permanente") {
		t.Error("bônus permanente não tem selo")
	}
	if body := get(s, "GET", "/nota").Body.String(); !strings.Contains(body, "Bônus permanente") || !strings.Contains(body, "Punição por poucas kills") ||
		!strings.Contains(body, `<span class="tag ours">`+stats.Version+`</span>`) {
		t.Error("/nota sem as regras da " + stats.Version)
	}
}

// Regra: a posição do TOP 5 no selo é a mesma do perfil (rankOf, com empate dividindo a posição),
// e quem empata com o 5º também ganha o bônus.
func TestNota12TopsMatchProfileRank(t *testing.T) {
	snap := fake.New(now).Snapshot(now)
	// Empate em Aim entre todo mundo: o desempate por Leetify Rating não pode tirar o bônus.
	for _, e := range snap.Entries {
		if e.Profile != nil {
			cp := *e.Profile
			aim := 70.0
			cp.Rating.Aim = &aim
			e.Profile = &cp
		}
	}
	_, v := siteFrom(t, snap)
	all := v.Ranked()
	checked := 0
	for _, p := range all {
		for _, top := range p.Score.Tops {
			def := stats.RankingByID(top.ID)
			if def == nil || def.Steam || def.Faceit {
				continue
			}
			if r, _ := rankOf(all, p, def.Get, def.Desc); r != top.Pos {
				t.Errorf("%s em %s: selo diz %dº, perfil diz %dº", p.Name, top.ID, top.Pos, r)
			}
			checked++
		}
		if !slices.ContainsFunc(p.Score.Tops, func(r stats.RankTop) bool { return r.ID == "aim" && r.Pos == 1 }) {
			t.Errorf("%s empata em 1º no Aim e devia ganhar o bônus; veio %+v", p.Name, p.Score.Tops)
		}
	}
	if checked == 0 {
		t.Fatal("nenhum TOP 5 conferido")
	}
}
