package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/party"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// Regra: no sorteio do mix, quem está fora do ranking entra com a própria nota, não com a
// mediana, e não puxa a mediana de quem não tem nota. Os ranks continuam sem ele.
func TestMixRatingForaDoRanking(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	snap := fake.New(now).Snapshot(now)
	for i := range snap.Friends {
		if snap.Friends[i].Steam64ID == fake.ID(1) {
			snap.Friends[i].ForaDoRanking = true
		}
	}
	v := stats.Build(snap, now)
	a := v.ByID[fake.ID(1)]
	if a.ScoreValue() == nil {
		t.Fatal("Alfa fora do ranking devia ter nota própria")
	}
	if got := rating(v, a.ID); got != *a.ScoreValue() {
		t.Errorf("mix com o Alfa: %v, queria a nota dele %v", got, *a.ScoreValue())
	}
	// A mediana (de quem não tem nota) é só da matilha ranqueada.
	var ranked []float64
	for _, p := range v.Ranked() {
		if s := p.ScoreValue(); s != nil {
			ranked = append(ranked, *s)
		}
	}
	median := rating(v, "76561198000099999")
	found := false
	for _, x := range ranked {
		found = found || x == median
	}
	if !found || median == *a.ScoreValue() {
		t.Errorf("mediana %v devia sair só das notas ranqueadas %v", median, ranked)
	}
	for _, r := range v.Rankings {
		for _, e := range r.Entries {
			if e.ID == a.ID {
				t.Errorf("Alfa apareceu no rank %s", r.Def.ID)
			}
		}
	}
}

// Regra: quem está fora do ranking não aparece nos avisos e listas da bot: nem no aviso da partida
// (nomes, destaques e jogada), nem em marco de Premier, sequência, ace e 30 kills, /partidas, /dupla, /mapas, no aviso de quem
// está no CS2 e no Sugerir horário. A partida só dele não vira aviso.
func TestBotSemQuemEstaForaDoRanking(t *testing.T) {
	const nome = "Zebedeu"
	w := fake.New(t0)
	w.Players[fake.ID(4)].Friend.Nome = nome
	w.Players[fake.ID(4)].Friend.ForaDoRanking = true
	s := NewState()
	Diff(stats.Build(comBoards(w.Snapshot(t0)), t0), s, t0, "https://x")
	t1 := t0.Add(10 * time.Minute)
	w.AddGame(t1, fake.Game{ID: "trio-fora", Map: "de_ancient", Source: "matchmaking", Ago: 2 * time.Minute,
		Mine: 13, Them: 4, Team: []int{1, 3, 4}, Kills: map[int]int{1: 14, 3: 12, 4: 34}, Aces: map[int]int{4: 2}})
	w.AddGame(t1, fake.Game{ID: "so-ele", Map: "de_anubis", Source: "matchmaking", Ago: 3 * time.Minute,
		Mine: 13, Them: 2, Team: []int{4}, Kills: map[int]int{4: 33}, Aces: map[int]int{4: 1}})
	for i := range 5 {
		w.AddGame(t1, fake.Game{ID: "dupla-fora-" + string(rune('a'+i)), Map: "de_ancient", Source: "matchmaking",
			Ago: time.Duration(30+i) * time.Hour, Mine: 13, Them: 7, Team: []int{3, 4}, Kills: map[int]int{3: 15, 4: 20}})
	}
	v := stats.Build(comBoards(w.Snapshot(t1)), t1)
	v.ByID[fake.ID(4)].Playing = true
	v.ByID[fake.ID(3)].Playing = true
	// Marco de Premier e sequência de vitórias: ele e o Bravo passam de um milhar, e os dois estão
	// com 7 vitórias seguidas. Só o Bravo vira aviso.
	s.Premier[fake.ID(4)], s.Premier[fake.ID(2)] = 14900, 17900
	v.ByID[fake.ID(4)].Streak, v.ByID[fake.ID(2)].Streak = 7, 7

	var avisou, premBravo, wsBravo bool
	for _, e := range DiffCom(v, s, t1, "https://x", party.Config{Min: 2, Destaques: true}) {
		avisou = avisou || strings.HasPrefix(e.Key, "party:trio-fora:")
		premBravo = premBravo || strings.HasPrefix(e.Key, "prem:"+fake.ID(2)+":")
		wsBravo = wsBravo || strings.HasPrefix(e.Key, "ws:"+fake.ID(2)+":")
		if strings.Contains(e.Key, fake.ID(4)) {
			t.Errorf("aviso %s é dele", e.Key)
		}
		if strings.HasPrefix(e.Key, "party:so-ele:") {
			t.Errorf("partida só dele virou aviso: %s", e.Text)
		}
		if strings.Contains(e.Text, nome) {
			t.Errorf("aviso %s cita %s: %s", e.Key, nome, e.Text)
		}
	}
	if !avisou || !premBravo || !wsBravo {
		t.Fatalf("continuam os avisos da matilha: partida %v, Premier do Bravo %v, sequência do Bravo %v", avisou, premBravo, wsBravo)
	}
	for what, text := range map[string]string{
		"/partidas": feedText(v, 20), "/dupla": duoText(v), "/mapas": mapsText(v),
		"Sugerir horário": (&Bot{}).hourText(v, -100, t1),
	} {
		if strings.Contains(text, nome) {
			t.Errorf("%s cita %s: %s", what, nome, text)
		}
	}
	st := NewState()
	for _, p := range st.claimPlaying(v, t1, 1) {
		if p.ID == fake.ID(4) {
			t.Error("ele entrou no aviso de quem está no CS2")
		}
	}
}

// Regra: na bot, os clipes de quem está fora do ranking saem do /clips e do clip da semana; só
// aparecem pedindo os dele (/clips nome), com o link para o perfil, e o botão de mandar segue achando.
func TestBotClipesForaDoRanking(t *testing.T) {
	w := fake.New(t0)
	w.Players[fake.ID(4)].Friend.ForaDoRanking = true
	snap := w.Snapshot(t0)
	zc := allstar.Clip{ID: "zeb1", Title: "Ace", SteamID: fake.ID(4), URL: "https://allstar.gg/clip?clip=zeb1", CreatedAt: t0.Add(-time.Hour), Play: 90}
	ac := allstar.Clip{ID: "alfa1", Title: "Triple", SteamID: fake.ID(1), URL: "https://allstar.gg/clip?clip=alfa1", CreatedAt: t0.Add(-time.Hour), Play: 30}
	snap.Clips = []allstar.Clip{zc, ac}
	snap.Week = &allstar.Week{Clip: zc, Latest: []allstar.Clip{zc, ac}, From: t0.Add(-7 * 24 * time.Hour), To: t0}
	v := stats.Build(snap, t0)
	b := &Bot{Site: "https://x"}
	for _, r := range b.reels(v, "") {
		if r.steam == fake.ID(4) {
			t.Fatalf("clipe dele no /clips: %+v", r)
		}
	}
	own := b.reels(v, fake.ID(4))
	if len(own) != 1 || own[0].key != "azeb1" || reelPage(v, own[0]) != "/player/"+fake.ID(4)+"#c-zeb1" {
		t.Fatalf("/clips dele: %+v", own)
	}
	if v.Week == nil || v.Week.Clip.ID != "alfa1" {
		t.Fatalf("clip da semana sem ele: %+v", v.Week)
	}
	if _, ok := clipByKey(v, allstar.ClipKey("zeb1")); !ok {
		t.Fatal("o botão de mandar o clipe do perfil dele tem que achar o clipe")
	}
}
