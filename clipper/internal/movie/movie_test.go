package movie

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActions(t *testing.T) {
	takes := []Take{
		{Name: "a", Slot: 3, Shots: []Shot{{Start: 6400, End: 7000}}},
		{Name: "b", Slot: 13, Shots: []Shot{{Start: 9000, End: 9500}}},
	}
	seqs := Actions(takes, 60, 64, []string{"cl_crosshairsize 2"})
	if len(seqs) != 2 {
		t.Fatalf("%d sequências", len(seqs))
	}
	at := func(s Sequence, tick int) []string {
		var c []string
		for _, a := range s.Actions {
			if a.Tick == tick {
				c = append(c, a.Cmd)
			}
		}
		return c
	}
	first := strings.Join(at(seqs[0], setupTick), "\n")
	// O pulo vai para um tick antes da preparação: pular e dar spec_player juntos faz o jogo
	// ignorar o spec_player.
	for _, want := range []string{"sv_cheats 1", "cl_crosshairsize 2", "demo_gototick 6335"} {
		if !strings.Contains(first, want) {
			t.Errorf("faltou %q no tick %d:\n%s", want, setupTick, first)
		}
	}
	if got := strings.Join(at(seqs[0], 6336), " | "); !strings.Contains(got, "host_framerate 60") {
		t.Errorf("preparação: %q", got)
	}
	if got := at(seqs[0], 6396); len(got) != 1 || got[0] != "pause_playback" {
		t.Errorf("pausa: %q", got)
	}
	if got := strings.Join(at(seqs[0], 6400), " | "); got != "spec_mode 1 | spec_player 3 | startmovie a_p00_ jpg wav" {
		t.Errorf("começo: %q", got)
	}
	if got := at(seqs[0], 7064); len(got) != 1 || got[0] != "go_to_next_sequence" {
		t.Errorf("fim da primeira: %q", got)
	}
	if got := at(seqs[1], 9502); len(got) != 1 || got[0] != "quit" {
		t.Errorf("a última precisa fechar o jogo: %q", got)
	}
}

func TestActionsEarlyMoment(t *testing.T) {
	seqs := Actions([]Take{{Name: "a", Slot: 1, Shots: []Shot{{Start: 100, End: 400}}}}, 60, 64, nil)
	for _, a := range seqs[0].Actions {
		if a.Tick < setupTick {
			t.Fatalf("ação antes do tick %d: %+v", setupTick, a)
		}
	}
}

func TestActionsOneSequencePerPart(t *testing.T) {
	seqs := Actions([]Take{{Name: "a", Slot: 3, Shots: []Shot{{Start: 6400, End: 6700}, {Start: 8000, End: 8300, Slow: 2}}}}, 60, 64, nil)
	if len(seqs) != 2 {
		t.Fatalf("%d sequências", len(seqs))
	}
	var names []string
	for _, s := range seqs {
		for _, a := range s.Actions {
			if strings.HasPrefix(a.Cmd, "startmovie ") {
				names = append(names, a.Cmd)
			}
		}
	}
	if strings.Join(names, ",") != "startmovie a_p00_ jpg wav,startmovie a_p01_ jpg wav" {
		t.Fatal(names)
	}
	// A tomada lenta renderiza o dobro de quadros por segundo de jogo.
	if !has(seqs[1].Actions, "host_framerate 120") || !has(seqs[0].Actions, "host_framerate 60") {
		t.Fatalf("host_framerate: %+v", seqs)
	}
}

func TestAddSearchPath(t *testing.T) {
	gi := "\tSearchPaths\n\t{\n\t\tGame_LowViolence\tcsgo_lv\n\n\t\tGame\tcsgo\n\t\tGame\tcsgo_imported\n\t}\n"
	out, err := AddSearchPath([]byte(gi))
	if err != nil {
		t.Fatal(err)
	}
	want := "\t\tGame\tcsgo/csdm\n\t\tGame\tcsgo\n\t\tGame\tcsgo_imported"
	if !strings.Contains(string(out), want) {
		t.Fatalf("%s", out)
	}
	again, _ := AddSearchPath(out)
	if strings.Count(string(again), "csgo/csdm") != 1 {
		t.Fatal("pôs a pasta duas vezes")
	}
	if _, err := AddSearchPath([]byte("nada")); err == nil {
		t.Fatal("aceitou gameinfo sem Game csgo")
	}
}

func TestAddSearchPathCRLF(t *testing.T) {
	gi := "\t\t\tGame_LowViolence\tcsgo_lv\r\n\t\t\tGame\tcsgo\r\n\t\t\tGame\tcsgo_imported\r\n"
	out, err := AddSearchPath([]byte(gi))
	if err != nil {
		t.Fatal(err)
	}
	if want := "\t\t\tGame\tcsgo/csdm\r\n\t\t\tGame\tcsgo\r\n"; !strings.Contains(string(out), want) {
		t.Fatalf("%q", out)
	}
}

func TestName(t *testing.T) {
	if got := Name("R04 Lobo-Mau!"); got != "r04_lobo_mau" {
		t.Fatal(got)
	}
}

func has(a []Action, cmd string) bool {
	for _, x := range a {
		if x.Cmd == cmd {
			return true
		}
	}
	return false
}

// O lance abre do preto e fecha escurecendo; nas emendas do meio só o som ganha rampa.
func TestFades(t *testing.T) {
	v, a := fades{in: fadeIn, out: fadeOut}.filters(5)
	if v != "fade=t=in:st=0:d=0.300,fade=t=out:st=3.800:d=1.200" {
		t.Fatalf("vídeo: %q", v)
	}
	if a != "afade=t=in:st=0:d=0.300,afade=t=out:st=3.800:d=1.200" {
		t.Fatalf("som: %q", a)
	}
	if v, a := seam.filters(2); v != "" || a != "afade=t=in:st=0:d=0.030,afade=t=out:st=1.970:d=0.030" {
		t.Fatalf("emenda: %q %q", v, a)
	}
	// Tomada curtinha: os fades encolhem para caber na metade dela.
	if v, _ := (fades{out: fadeOut}).filters(1); v != "fade=t=out:st=0.500:d=0.500" {
		t.Fatalf("curta: %q", v)
	}
}

func TestBrandFilter(t *testing.T) {
	mv := &Movie{}
	dir := t.TempDir()
	vf, args, err := mv.brand(dir, "[0:v]scale=1920:1080[v]", []string{"-i", "a"}, 2, 60)
	if err != nil {
		t.Fatal(err)
	}
	want := "[0:v]scale=1920:1080[vb];[2:v]scale=1920:1080,format=rgba,fade=t=out:st=0.450:d=0.450:alpha=1[cd];[vb][cd]overlay=0:0:eof_action=pass,format=yuv420p[v]"
	if vf != want {
		t.Errorf("filtro:\n%s\nquero:\n%s", vf, want)
	}
	if len(args) != 10 || args[9] != filepath.Join(dir, "bnf-card.png") {
		t.Errorf("args %q", args)
	}
	if st, err := os.Stat(filepath.Join(dir, "bnf-card.png")); err != nil || st.Size() < 1000 {
		t.Errorf("arte: %v", err)
	}
	// Com a arte, o vídeo não faz fade do preto (a arte some por cima dele); o som faz.
	v, a := fades{in: fadeIn, out: fadeOut, card: true}.filters(5)
	if strings.Contains(v, "fade=t=in") || !strings.Contains(a, "afade=t=in") {
		t.Errorf("fades com arte: %q %q", v, a)
	}
}
