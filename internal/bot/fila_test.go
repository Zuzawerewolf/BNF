package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// O /fila mostra a fila inteira, com o dono de cada partida, e marca as de quem perguntou.
func TestFilaMostraTodas(t *testing.T) {
	now := time.Now()
	board := clipper.OpenBoard(t.TempDir())
	board.SetStatus(clipper.Status{At: now, Current: "CSGO-a-a-a-a-aaaaa", Queue: []clipper.QueueJob{
		{Code: "CSGO-a-a-a-a-aaaaa", Steam64: "1"},
		{Code: "CSGO-b-b-b-b-bbbbb", Steam64: "2"},
		{Code: "CSGO-c-c-c-c-ccccc", Steam64: "3"},
	}})
	v := &stats.View{ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Flepy"}, "2": {ID: "2", Name: "Zuza"}}}
	b := &Bot{Board: board}
	got := b.queueText("2", v, now)
	for _, want := range []string{"Na fila (3)", "…aaaaa (Flepy): gravando agora", "…bbbbb (<b>sua</b>): 2ª da fila", "…ccccc (alguém da matilha): 3ª da fila"} {
		if !strings.Contains(got, want) {
			t.Fatalf("sem %q em:\n%s", want, got)
		}
	}
	// Sem /eusou, a fila aparece igual, só sem nada marcado como seu.
	if got := b.queueText("", v, now); !strings.Contains(got, "Na fila (3)") || strings.Contains(got, "sua") {
		t.Fatalf("sem /eusou:\n%s", got)
	}
}
