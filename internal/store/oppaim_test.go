package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/leetify"
	"github.com/Zuzawerewolf/BNF/internal/store"
)

// Regra: a nota de Aim de quem não está na lista é lida do perfil só nas partidas novas, no máximo
// 10 por ciclo, uma vez por steam64. No board fica só a marca (97 ou mais); perfil privado ou sem
// conta fica sem marca e não é lido de novo.
func TestOppAimCapAndMissingProfiles(t *testing.T) {
	now := time.Now().UTC()
	w := fake.New(now)
	pf := func(v float64) *float64 { return &v }
	var enemy []int
	w.Mutate(func(w *fake.World) {
		for n := 20; n < 33; n++ { // 13 de fora da lista: passa do teto de 10 por ciclo
			pr := &leetify.Profile{PrivacyMode: "public", Steam64ID: fake.ID(n), Rating: leetify.Rating{Aim: pf(50)}}
			pl := &fake.Player{Friend: friends.Friend{Nome: fmt.Sprintf("Fora%d", n), Steam64ID: fake.ID(n)}, Profile: pr}
			switch n {
			case 20:
				pr.Rating.Aim = pf(98)
			case 21:
				pr.PrivacyMode = "private"
			case 22:
				pl.Status = 404
			case 23:
				pr.Rating.Aim = pf(97)
			case 24:
				pr.Rating.Aim = pf(96.9)
			}
			w.Players[fake.ID(n)] = pl
			enemy = append(enemy, n)
		}
		// Convidado do lado da matilha: nunca é suspeito, então o perfil não é lido.
		w.Players[fake.ID(40)] = &fake.Player{Friend: friends.Friend{Nome: "Parceiro", Steam64ID: fake.ID(40)},
			Profile: &leetify.Profile{PrivacyMode: "public", Steam64ID: fake.ID(40), Rating: leetify.Rating{Aim: pf(99)}}}
	})
	w.AddGame(now, fake.Game{ID: "aim-1", Map: "de_inferno", Source: "matchmaking", Ago: 5 * time.Minute,
		Mine: 13, Them: 5, Team: []int{1, 40}, Enemy: enemy, Kills: map[int]int{1: 20}})
	r := refresher(t, w)

	read := func(s *store.Snapshot) map[string]store.BoardPlayer {
		out := map[string]store.BoardPlayer{}
		for _, p := range s.Boards["aim-1"].Players {
			if p.ID == fake.ID(1) && (p.AimRead || p.AimFlag) {
				t.Fatal("quem está na lista não tem o perfil lido para a regra de Aim")
			}
			if p.ID == fake.ID(40) && (p.AimRead || p.AimFlag) {
				t.Fatal("quem jogou do lado da matilha não tem o perfil lido para a regra de Aim")
			}
			if p.AimRead {
				out[p.ID] = p
			}
		}
		return out
	}
	s1 := r.Refresh(context.Background())
	team := map[string]int{}
	for _, p := range s1.Boards["aim-1"].Players {
		team[p.ID] = p.Team
	}
	if t40, ok := team[fake.ID(40)]; !ok || t40 != team[fake.ID(1)] {
		t.Fatalf("o Parceiro tinha que estar no board, no time do Alfa: %v", team)
	}
	if n := len(read(s1)); n != 10 || len(s1.OppAim) != 10 {
		t.Fatalf("primeiro ciclo leu %d perfis (cache %d), queria o teto de 10", n, len(s1.OppAim))
	}
	s2 := r.Refresh(context.Background())
	got := read(s2)
	if len(got) != 13 {
		t.Fatalf("o resto ficava para o ciclo seguinte: %d de 13", len(got))
	}
	for n, want := range map[int]bool{20: true, 21: false, 22: false, 23: true, 24: false, 25: false} {
		if got[fake.ID(n)].AimFlag != want {
			t.Errorf("Fora%d: marca de Aim %v, queria %v", n, got[fake.ID(n)].AimFlag, want)
		}
	}
	if a := s2.OppAim[fake.ID(20)].Aim; a == nil || *a != 98 {
		t.Errorf("o número fica no cache por steam64: %v", a)
	}
	at := s2.OppAim[fake.ID(20)].At
	s3 := r.Refresh(context.Background())
	if !s3.OppAim[fake.ID(20)].At.Equal(at) || len(read(s3)) != 13 {
		t.Error("perfil já lido não pode ser lido de novo")
	}
}
