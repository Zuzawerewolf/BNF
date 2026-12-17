package bot

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/steam"
)

func TestMatilhaEntraQuemEstaNoGrupo(t *testing.T) {
	ft := &fakeTelegram{members: map[int64]string{70001: "member", 70002: "member", 70003: "administrator"}}
	b, _, _ := subBot(t, ft)
	srv := fake.Steam()
	t.Cleanup(srv.Close)
	sc := steam.NewClient(fake.SteamKey)
	sc.BaseURL = srv.URL
	j, err := friends.OpenJoined(filepath.Join(t.TempDir(), "matilha.json"))
	if err != nil {
		t.Fatal(err)
	}
	joins := 0
	b.Joined, b.Steam, b.Base, b.OnJoin = j, sc, fake.New(t0).Friends(), func() { joins++ }
	b.Admins = map[int64]bool{9: true}
	ctx := context.Background()
	say := func(from int64, text string) string {
		before := len(ft.sentTo(from))
		b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: from, Type: "private"}, From: &User{ID: from, Username: "u" + string(rune('a'+from%26))}, Text: text}})
		got := ft.sentTo(from)
		if len(got) != before+1 {
			t.Fatalf("%q: queria uma resposta, veio %q", text, got[before:])
		}
		return got[len(got)-1]
	}

	if got := say(80000, "/matilha https://steamcommunity.com/id/lobo41"); !strings.Contains(got, "Só quem está no grupo") || len(j.List()) != 0 {
		t.Fatalf("quem não está no grupo entrou: %q", got)
	}
	if got := say(70001, "/matilha"); !strings.Contains(got, "link do seu perfil da Steam") {
		t.Fatalf("sem link, explica: %q", got)
	}
	if got := say(70001, "/matilha https://steamcommunity.com/id/ninguem"); !strings.Contains(got, "não achou esse perfil") {
		t.Fatalf("apelido que não existe: %q", got)
	}
	if got := say(70001, "/matilha repa"); !strings.Contains(got, "Não entendi esse link") {
		t.Fatalf("texto solto não é link: %q", got)
	}

	// Link de apelido: a Steam resolve, e o nick vem do nome na Steam.
	got := say(70001, "/matilha https://steamcommunity.com/id/lobo41/")
	if !strings.Contains(got, "Você entrou na matilha como <b>persona-41</b>") {
		t.Fatalf("entrada: %q", got)
	}
	list := j.List()
	if len(list) != 1 || list[0].Steam64ID != fake.ID(41) || list[0].Telegram != "70001" || list[0].By != 70001 {
		t.Fatalf("matilha.json: %+v", list)
	}
	if joins != 1 {
		t.Fatalf("OnJoin chamado %d vezes", joins)
	}
	if b.linkedSteam(&User{ID: 70001}, b.view) != fake.ID(41) {
		t.Fatal("quem entrou já fica ligado, sem precisar do /eusou")
	}
	if got := say(70001, "/matilha https://steamcommunity.com/id/lobo42"); !strings.Contains(got, "já está na matilha") || len(j.List()) != 1 {
		t.Fatalf("a mesma conta do Telegram entrou duas vezes: %q", got)
	}

	// Quem já está no friends.json não entra de novo; nick repetido também não.
	if got := say(70002, "/matilha https://steamcommunity.com/profiles/"+fake.ID(1)); !strings.Contains(got, "já está na matilha") {
		t.Fatalf("steam da lista: %q", got)
	}
	if got := say(70002, "/matilha "+fake.ID(43)+" alfa"); !strings.Contains(got, "nick já é de outra pessoa") {
		t.Fatalf("nick repetido: %q", got)
	}
	if got := say(70002, "/matilha "+fake.ID(43)+"  Lobo   Mau "); !strings.Contains(got, "<b>Lobo Mau</b>") {
		t.Fatalf("nick escolhido: %q", got)
	}

	// Tirar é só de admin, e só de quem entrou pela bot.
	if got := say(70001, "/matilha tirar Lobo Mau"); !strings.Contains(got, "Só admin") || len(j.List()) != 2 {
		t.Fatalf("não admin tirou: %q", got)
	}
	if got := say(9, "/matilha tirar Alfa"); !strings.Contains(got, "só sai pelo arquivo") {
		t.Fatalf("tirar quem está no friends.json: %q", got)
	}
	if got := say(9, "/matilha tirar persona-41"); !strings.Contains(got, "Tirei <b>persona-41</b>") || len(j.List()) != 1 {
		t.Fatalf("tirar: %q %+v", got, j.List())
	}
	if b.linkedSteam(&User{ID: 70001}, nil) != "" {
		t.Fatal("quem saiu continuou ligado")
	}

	// Admin põe outra pessoa sem estar no grupo, e a conta dele não fica ligada a ela.
	if got := say(9, "/matilha https://steamcommunity.com/id/lobo44"); !strings.Contains(got, "Entrou na matilha como") {
		t.Fatalf("admin: %q", got)
	}
	if b.linkedSteam(&User{ID: 9}, nil) != "" {
		t.Fatal("admin ficou ligado a quem ele colocou")
	}
	if joins != 4 {
		t.Fatalf("OnJoin: %d", joins)
	}
}

func TestMatilhaLimitaTentativas(t *testing.T) {
	ft := &fakeTelegram{members: map[int64]string{70001: "member"}}
	b, _, _ := subBot(t, ft)
	srv := fake.Steam()
	t.Cleanup(srv.Close)
	sc := steam.NewClient(fake.SteamKey)
	sc.BaseURL = srv.URL
	j, _ := friends.OpenJoined(filepath.Join(t.TempDir(), "matilha.json"))
	b.Joined, b.Steam = j, sc
	ctx := context.Background()
	for i := 0; i < joinTries+1; i++ {
		b.handle(ctx, Update{Message: &Message{MessageID: 1, Chat: Chat{ID: 70001, Type: "private"}, From: &User{ID: 70001}, Text: "/matilha https://steamcommunity.com/id/ninguem"}})
	}
	got := ft.sentTo(70001)
	if !strings.Contains(got[len(got)-1], "muitas tentativas") {
		t.Fatalf("sem limite: %q", got)
	}
}
