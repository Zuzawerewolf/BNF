package friends

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestJoinedAddMergeRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matilha.json")
	j, err := OpenJoined(path)
	if err != nil {
		t.Fatal(err)
	}
	base := []Friend{{Nome: "Zuza", Steam64ID: "76561198000000001"}}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	if err := j.Add(Member{Friend: Friend{Nome: "Repa", Steam64ID: "76561198000000002", Telegram: "77777"}, By: 77777, At: now}, base, false); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		m     Member
		admin bool
		want  error
	}{
		{Member{Friend: Friend{Nome: "Outro", Steam64ID: "76561198000000001"}, By: 1}, false, ErrAlready},
		{Member{Friend: Friend{Nome: "Outro", Steam64ID: "76561198000000002"}, By: 1}, false, ErrAlready},
		{Member{Friend: Friend{Nome: " zuza ", Steam64ID: "76561198000000003"}, By: 1}, false, ErrNameTaken},
		{Member{Friend: Friend{Nome: "Flepy", Steam64ID: "76561198000000003"}, By: 77777}, false, ErrOnePerAccount},
		{Member{Friend: Friend{Nome: "Flepy", Steam64ID: "123"}, By: 2}, false, ErrBadSteam},
		{Member{Friend: Friend{Nome: "\u200b ", Steam64ID: "76561198000000003"}, By: 2}, false, ErrBadName},
	}
	for _, c := range cases {
		if err := j.Add(c.m, base, c.admin); !errors.Is(err, c.want) {
			t.Fatalf("%+v: queria %v, veio %v", c.m, c.want, err)
		}
	}
	// Admin pode pôr mais de uma pessoa.
	if err := j.Add(Member{Friend: Friend{Nome: "Flepy", Steam64ID: "76561198000000003"}, By: 777}, base, true); err != nil {
		t.Fatal(err)
	}

	// Outra instância lê o mesmo arquivo.
	other, err := OpenJoined(path)
	if err != nil {
		t.Fatal(err)
	}
	got := other.Merge(base)
	if len(got) != 3 || got[0].Nome != "Zuza" || got[1].Nome != "Repa" || got[1].Telegram != "77777" || got[2].Nome != "Flepy" {
		t.Fatalf("merge: %+v", got)
	}
	// Quem já está no friends.json fica como lá, mesmo se o arquivo tiver a pessoa.
	if got := other.Merge([]Friend{{Nome: "Repa Lista", Steam64ID: "76561198000000002"}}); len(got) != 2 || got[0].Nome != "Repa Lista" {
		t.Fatalf("lista do repositório manda: %+v", got)
	}

	if m, ok, err := other.Remove("76561198000000002"); err != nil || !ok || m.Nome != "Repa" {
		t.Fatalf("remove: %+v %v %v", m, ok, err)
	}
	if changed, err := j.Reload(); err != nil || !changed || len(j.List()) != 1 {
		t.Fatalf("reload depois da outra instância: %v %v %+v", changed, err, j.List())
	}
}

func TestJoinedUnreadableIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matilha.json")
	os.WriteFile(path, []byte("{quebrado"), 0o600)
	j, err := OpenJoined(path)
	if err == nil {
		t.Fatal("arquivo quebrado tinha que dar erro")
	}
	if err := j.Add(Member{Friend: Friend{Nome: "Repa", Steam64ID: "76561198000000002"}, By: 1}, nil, false); !errors.Is(err, ErrJoinedUnreadable) {
		t.Fatalf("gravou por cima: %v", err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "{quebrado" {
		t.Fatalf("arquivo mudou: %q", raw)
	}
	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatal("cópia do arquivo quebrado não ficou")
	}
}

func TestSteamRef(t *testing.T) {
	cases := []struct{ in, id, vanity string }{
		{"76561198000000002", "76561198000000002", ""},
		{"https://steamcommunity.com/profiles/76561198000000002/", "76561198000000002", ""},
		{"<https://leetify.com/app/profile/76561198000000002>", "76561198000000002", ""},
		{"https://steamcommunity.com/id/repahamimir/", "", "repahamimir"},
		{"steamcommunity.com/id/flepyflopy", "", "flepyflopy"},
		{"https://www.steamcommunity.com/id/flepy_flopy-2?l=pt", "", "flepy_flopy-2"},
	}
	for _, c := range cases {
		id, vanity, ok := SteamRef(c.in)
		if !ok || id != c.id || vanity != c.vanity {
			t.Fatalf("%q: %q %q %v", c.in, id, vanity, ok)
		}
	}
	for _, bad := range []string{"", "repa", "https://evil.com/id/x", "https://steamcommunity.com/id/a/b", "https://steamcommunity.com/groups/x"} {
		if _, _, ok := SteamRef(bad); ok {
			t.Fatalf("%q não podia passar", bad)
		}
	}
}

func TestCleanName(t *testing.T) {
	if got := CleanName("  Repa\n\u202e Hamimir  "); got != "Repa Hamimir" {
		t.Fatalf("%q", got)
	}
	if got := []rune(CleanName(string(make([]rune, 0)) + "abcdefghijklmnopqrstuvwxyz0123456789")); len(got) != NameMax {
		t.Fatalf("não cortou: %d", len(got))
	}
}

// Na CI o relógio do disco é grosso: duas gravações seguidas podem ter a mesma data. A releitura
// precisa perceber a mudança mesmo assim.
func TestJoinedReloadSameMtime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matilha.json")
	j, _ := OpenJoined(path)
	if err := j.Add(Member{Friend: Friend{Nome: "Repa", Steam64ID: "76561198000000002"}, By: 1}, nil, false); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(path)
	other, _ := OpenJoined(path)
	if err := other.Add(Member{Friend: Friend{Nome: "Flepy", Steam64ID: "76561198000000003"}, By: 2}, nil, false); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(path, st.ModTime(), st.ModTime())
	if changed, err := j.Reload(); err != nil || !changed || len(j.List()) != 2 {
		t.Fatalf("não viu a gravação da outra instância: %v %v %+v", changed, err, j.List())
	}
}
