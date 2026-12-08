package web

import (
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/pros"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Os pros entram com o perfil de gente da lista falsa, para a página ter nota, estilo e "parecido com".
func TestProPagesWithPros(t *testing.T) {
	w := fake.New(now)
	snap := w.Snapshot(now)
	snap.Pros = map[string]*store.Entry{}
	for i, id := range []string{fake.ID(1), fake.ID(2), fake.ID(3)} {
		e := *snap.Entries[id]
		for j := range e.Matches {
			e.Matches[j].Shots = e.Matches[j].Kills * (5 + 5*i)
		}
		snap.Pros["pro"+id] = &e
		snap.ProList = append(snap.ProList, pros.Pro{Nick: "pro" + id[len(id)-2:], Steam: "pro" + id, Team: "FURIA", Rank: 1})
	}
	for _, e := range snap.Entries {
		for j := range e.Matches {
			e.Matches[j].Shots = e.Matches[j].Kills * 9
		}
	}
	v := stats.Build(snap, now)
	s := site(t)
	if err := s.Update(v, now); err != nil {
		t.Fatalf("site não monta com pros: %v", err)
	}
	for _, p := range v.Available() {
		body := get(s, "GET", "/player/"+p.ID).Body.String()
		if strings.Contains(body, "error calling") {
			t.Fatalf("perfil de %s com erro de template", p.Name)
		}
	}
	_ = leetify.StatusOK
}
