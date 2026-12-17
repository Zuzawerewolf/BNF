package subs

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// mp4 tem só o cabeçalho ftyp, que é o que o Sniff olha.
func mp4(n int) []byte {
	b := append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...)
	return append(b, bytes.Repeat([]byte{1}, n)...)
}

func TestAddVideoAndDelete(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Add(Clip{Title: "  Ace\nna   Mirage ", By: 7}, bytes.NewReader(mp4(100)), 1<<20, now)
	if err != nil {
		t.Fatal(err)
	}
	if c.Title != "Ace na Mirage" || c.Mime != "video/mp4" || !strings.HasSuffix(c.File, ".mp4") || c.Path() != "/m/"+c.File {
		t.Fatalf("clipe: %+v", c)
	}
	f, got, err := s.OpenVideo(c.File)
	if err != nil || got.ID != c.ID {
		t.Fatalf("abrir vídeo: %v", err)
	}
	f.Close()
	// Outra instância lendo o mesmo diretório enxerga o clipe.
	other, _ := Open(dir)
	if list := other.List(); len(list) != 1 || list[0].ID != c.ID {
		t.Fatalf("a outra instância não viu: %+v", list)
	}
	if err := s.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "subs", c.File)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("o vídeo ficou no disco depois de apagar")
	}
	if len(other.List()) != 0 {
		t.Fatal("a outra instância continuou vendo o clipe apagado")
	}
}

func TestRejects(t *testing.T) {
	s, _ := Open(t.TempDir())
	if _, err := s.Add(Clip{}, strings.NewReader("<html>oi</html>"), 1<<20, now); !errors.Is(err, ErrNotVideo) {
		t.Errorf("html virou vídeo: %v", err)
	}
	if _, err := s.Add(Clip{}, bytes.NewReader(mp4(2000)), 1000, now); !errors.Is(err, ErrTooBig) {
		t.Errorf("passou do limite: %v", err)
	}
	if _, err := s.Add(Clip{}, nil, 0, now); !errors.Is(err, ErrNoContent) {
		t.Errorf("sem nada: %v", err)
	}
	if _, err := s.Add(Clip{Link: "https://evil.example/x"}, nil, 0, now); !errors.Is(err, ErrBadLink) {
		t.Errorf("link de fora: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(s.dir, "subs"))
	if len(entries) != 0 || len(s.List()) != 0 {
		t.Fatalf("sobrou lixo: %d arquivos, %d clipes", len(entries), len(s.List()))
	}
	for i := 0; i < PerDay; i++ {
		if _, err := s.Add(Clip{Link: "https://youtu.be/abcdefgh", By: 9}, nil, 0, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Add(Clip{Link: "https://youtu.be/abcdefgh", By: 9}, nil, 0, now); !errors.Is(err, ErrTooMany) {
		t.Errorf("limite por dia: %v", err)
	}
	if _, err := s.Add(Clip{Link: "https://youtu.be/abcdefgh", By: 9}, nil, 0, now.Add(25*time.Hour)); err != nil {
		t.Errorf("no dia seguinte tinha que voltar: %v", err)
	}
	if _, _, err := s.OpenVideo("../subs.key"); err == nil {
		t.Fatal("abriu arquivo fora da pasta de vídeos")
	}
}

func TestLinks(t *testing.T) {
	for in, want := range map[string]string{
		"youtu.be/abc123XYZ":                      "https://youtu.be/abc123XYZ",
		"http://www.youtube.com/watch?v=abc#t=3":  "https://www.youtube.com/watch?v=abc",
		"https://medal.tv/games/cs2/clips/x":      "https://medal.tv/games/cs2/clips/x",
		"https://clips.twitch.tv/Algo":            "https://clips.twitch.tv/Algo",
		"https://allstar.gg/clip?clip=abc":        "https://allstar.gg/clip?clip=abc",
		"javascript:alert(1)":                     "",
		"https://youtube.com.evil.example/watch":  "",
		"https://user:pw@youtube.com/watch?v=abc": "",
		"https://youtube.com:8443/watch?v=abc":    "",
		"ftp://youtube.com/x":                     "",
	} {
		got, err := CleanLink(in)
		if want == "" {
			if err == nil {
				t.Errorf("%q devia ser recusado, veio %q", in, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%q = %q, queria %q", in, got, want)
		}
	}
	link, rest, ok := FindLink("olha esse ace https://youtu.be/abc123XYZ  insano")
	if !ok || link != "https://youtu.be/abc123XYZ" || rest != "olha esse ace insano" {
		t.Fatalf("FindLink: %q %q %v", link, rest, ok)
	}
	if _, _, ok := FindLink("bom dia matilha"); ok {
		t.Fatal("achou link onde não tem")
	}
	if id := (Clip{Link: "https://www.youtube.com/shorts/abcDEF12345"}).YouTubeID(); id != "abcDEF12345" {
		t.Fatalf("shorts: %q", id)
	}
	if h := (Clip{Link: "https://clips.twitch.tv/x"}).Host(); h != "Twitch" {
		t.Fatalf("host: %q", h)
	}
}

func TestPass(t *testing.T) {
	s, _ := Open(t.TempDir())
	tok := s.Sign(42, "@zuza", now.Add(time.Hour))
	p, ok := s.Verify(tok, now)
	if !ok || p.User != 42 || p.Name != "@zuza" {
		t.Fatalf("passe válido recusado: %+v %v", p, ok)
	}
	if _, ok := s.Verify(tok, now.Add(2*time.Hour)); ok {
		t.Fatal("passe vencido aceito")
	}
	bad := strings.Replace(tok, "1", "2", 1)
	if bad == tok {
		bad = tok[:len(tok)-1] + "A"
	}
	if _, ok := s.Verify(bad, now); ok {
		t.Fatal("passe adulterado aceito")
	}
	other, _ := Open(t.TempDir())
	if _, ok := other.Verify(tok, now); ok {
		t.Fatal("passe de outra chave aceito")
	}
}

// O clipe do gravador não entra duas vezes e tem limite à parte dos manuais.
func TestAutoKeyAndSeparateCap(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	c, err := s.Add(Clip{Title: "Ace na Mirage", SteamID: "76561198000000001", Source: SourceBNF, Key: "m1:76561198000000001:r7"}, bytes.NewReader(mp4(100)), 1<<20, now)
	if err != nil || !c.Auto() {
		t.Fatalf("gravado: %+v %v", c, err)
	}
	again, err := s.Add(Clip{Title: "Ace na Mirage", Source: SourceBNF, Key: "m1:76561198000000001:r7"}, bytes.NewReader(mp4(100)), 1<<20, now.Add(time.Minute))
	if !errors.Is(err, ErrDuplicate) || again.ID != c.ID || len(s.List()) != 1 {
		t.Fatalf("repetido: %+v %v %d", again, err, len(s.List()))
	}
	if _, err := s.Add(Clip{Title: "x", Source: "outro"}, bytes.NewReader(mp4(10)), 1<<20, now); err != nil {
		t.Fatal(err)
	}
	for _, x := range s.List() {
		if x.Title == "x" && x.Source != "" {
			t.Fatal("source desconhecido tinha que virar manual")
		}
	}

	// Enche os gravados além do limite: os manuais ficam.
	for i := 0; i < MaxAuto+2; i++ {
		if _, err := s.Add(Clip{Title: "lance", Source: SourceBNF, Key: fmt.Sprint("k", i)}, bytes.NewReader(mp4(10)), 1<<20, now.Add(time.Duration(i+2)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	auto, manual := 0, 0
	for _, x := range s.List() {
		if x.Auto() {
			auto++
		} else {
			manual++
		}
	}
	if auto != MaxAuto || manual != 1 {
		t.Fatalf("gravados %d (queria %d), manuais %d", auto, MaxAuto, manual)
	}
	if _, ok := s.ByKey("m1:76561198000000001:r7"); ok {
		t.Fatal("o gravado mais velho tinha que sair")
	}
}
