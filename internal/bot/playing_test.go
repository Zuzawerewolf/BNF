package bot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func viewJogando(ids ...string) *stats.View {
	v := &stats.View{ByID: map[string]*stats.Player{}}
	for _, id := range []string{"1", "2", "3", "4"} {
		p := &stats.Player{ID: id, Name: "P" + id}
		for _, on := range ids {
			if on == id {
				p.Playing = true
			}
		}
		v.Players = append(v.Players, p)
		v.ByID[id] = p
	}
	return v
}

func TestAvisoJogandoAgoraUmaVezPorSessao(t *testing.T) {
	s := NewState()
	now := time.Date(2026, 12, 8, 22, 0, 0, 0, time.UTC)
	if got := s.claimPlaying(viewJogando("1"), now, 2); got != nil {
		t.Fatalf("um sozinho não avisa: %v", got)
	}
	got := s.claimPlaying(viewJogando("1", "2"), now.Add(2*time.Minute), 2)
	if len(got) != 2 {
		t.Fatalf("dois no CS2 avisa: %v", got)
	}
	if again := s.claimPlaying(viewJogando("1", "2", "3"), now.Add(4*time.Minute), 2); again != nil {
		t.Fatal("mais gente entrando na mesma sessão não repete o aviso")
	}
	s.claimPlaying(viewJogando("1"), now.Add(30*time.Minute), 2)
	if again := s.claimPlaying(viewJogando("1", "2"), now.Add(40*time.Minute), 2); again != nil {
		t.Fatal("fechou e abriu de novo dentro do cooldown não avisa")
	}
	s.claimPlaying(viewJogando(), now.Add(2*time.Hour), 2)
	if again := s.claimPlaying(viewJogando("3", "4"), now.Add(3*time.Hour), 2); len(again) != 2 {
		t.Fatal("sessão nova depois do cooldown avisa de novo")
	}
	s2 := NewState()
	if got := s2.claimPlaying(viewJogando("1", "2"), now, 3); got != nil {
		t.Fatal("respeita o mínimo configurado")
	}
}

func TestAvisoJogandoChegaNoGrupo(t *testing.T) {
	ft, b := partyBot(t)
	now := time.Date(2026, 12, 8, 22, 0, 0, 0, time.UTC)
	v := viewJogando("1", "2")
	v.ByID["1"].Lobby, v.ByID["2"].Lobby = "999", "999"
	b.OnView(context.Background(), v, now)
	var achou bool
	for _, text := range ft.sentTo(-100) {
		if strings.Contains(text, "<b>P1</b> e <b>P2</b> estão jogando juntos no CS2 agora.") {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("aviso de jogando agora: %q", ft.sentTo(-100))
	}
}
