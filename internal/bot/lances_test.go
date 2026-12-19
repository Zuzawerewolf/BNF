package bot

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

const lanceMatch = "CSGO-aaaaa-aaaaa-aaaaa-aaaaa-aaaaa"

func lancesBot(t *testing.T) (*Bot, *fakeTelegram, *stats.View) {
	t.Helper()
	ft := &fakeTelegram{}
	srv := httptest.NewServer(ft)
	t.Cleanup(srv.Close)
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	board := clipper.OpenBoard(t.TempDir())
	played := time.Date(2026, 12, 18, 22, 10, 0, 0, time.UTC)
	board.SetCatalog(clipper.Catalog{Match: lanceMatch, Code: lanceMatch, Map: "de_mirage", PlayedAt: played, Players: 10, Pack: []string{"1", "2"},
		Moments: []clipper.Moment{
			{Key: lanceMatch + ":1:r3:100", Steam64: "1", Round: 3, Title: "Mirage AK-47 3K", Kills: 3, Score: 5},
			{Key: lanceMatch + ":2:r5:900", Steam64: "2", Round: 5, Title: "Mirage Bang em aliado: Flepy cego por 3,1 s", Kind: clipper.KindFail, Tags: []string{"vacilo", "bang"}, Score: 4},
			{Key: lanceMatch + ":1:r9:500", Steam64: "1", Round: 9, Title: "Mirage AWP 2K Wallbang", Kills: 2, Tags: []string{"wallbang"}, Score: 4.5},
		}}, played)
	v := &stats.View{ByID: map[string]*stats.Player{"1": {ID: "1", Name: "Flepy"}, "2": {ID: "2", Name: "Zuza"}},
		Matches: map[string]*stats.MatchInfo{"lt1": {ID: "lt1", Map: "de_mirage", At: played.Add(20 * time.Minute), DataSource: "matchmaking", MyScore: 13, TheirScore: 9, Players: []string{"1"}}}}
	b := &Bot{TG: tg, Board: board, Subs: st, Site: "https://x", StatePath: filepath.Join(t.TempDir(), "bot.json"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	b.Init()
	b.mu.Lock()
	b.view = v
	b.mu.Unlock()
	return b, ft, v
}

func TestLancesList(t *testing.T) {
	b, _, v := lancesBot(t)
	o := b.lancesList(v)
	if len(o.KB) < 2 || o.KB[0][0].Data != "L:m:"+lanceMatch+":a0" {
		t.Fatalf("lista sem a partida: %+v", o.KB)
	}
	// O modo e o placar vêm da partida do Leetify que bate com a demo.
	if got := o.KB[0][0].Text; !strings.Contains(got, "Mirage") || !strings.Contains(got, "Premier") || !strings.Contains(got, "13–9") {
		t.Fatalf("rótulo da partida: %q", got)
	}
	for _, d := range []string{"L:l", "L:m:" + lanceMatch + ":v0", "L:p:" + lanceMatch + ":2"} {
		if !discordButtonOK(d) || len(d) > 64 {
			t.Fatalf("botão %q não serve no Discord ou passa de 64 bytes", d)
		}
	}
}

func TestLancesMatchFilters(t *testing.T) {
	b, _, v := lancesBot(t)
	all, _ := b.lancesNav("m:"+lanceMatch+":a0", v)
	// Do maior para o menor, sem o mapa no título (já está no cabeçalho).
	i3k, iwb, ibang := strings.Index(all.Text, "AK-47 3K"), strings.Index(all.Text, "AWP 2K Wallbang"), strings.Index(all.Text, "Bang em aliado")
	if i3k < 0 || iwb < 0 || ibang < 0 || !(i3k < iwb && iwb < ibang) || strings.Contains(all.Text, "Mirage AK-47") {
		t.Fatalf("lances fora de ordem ou com o mapa:\n%s", all.Text)
	}
	if !strings.Contains(all.Text, "Da matilha: Flepy, Zuza") {
		t.Fatalf("sem quem jogou:\n%s", all.Text)
	}
	fails, _ := b.lancesNav("m:"+lanceMatch+":v0", v)
	if !strings.Contains(fails.Text, "Bang em aliado") || strings.Contains(fails.Text, "AK-47") {
		t.Fatalf("filtro de vacilos:\n%s", fails.Text)
	}
	var labels []string
	for _, row := range all.KB {
		for _, btn := range row {
			labels = append(labels, btn.Text)
		}
	}
	got := strings.Join(labels, "|")
	for _, want := range []string{"• Todos (3)", "3K+ (1)", "Especiais (1)", "Vacilos (1)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("faltou o filtro %q em %s", want, got)
		}
	}
	if strings.Contains(got, "Clutch") {
		t.Fatal("filtro vazio apareceu")
	}
}

func TestLancePickQueuesAndDelivers(t *testing.T) {
	b, ft, v := lancesBot(t)
	ctx := context.Background()
	b.Board.SetStatus(clipper.Status{At: time.Now(), RenderSecs: 240})
	q := &CallbackQuery{ID: "q", From: &User{ID: 77, FirstName: "Repa"}, Message: &Message{MessageID: 5, Chat: Chat{ID: -100, Type: "supergroup"}}}
	toast := b.lancesCallback(ctx, q, "p:"+lanceMatch+":1", v)
	if !strings.Contains(toast, "Pedido feito") {
		t.Fatalf("toast: %q", toast)
	}
	rs := b.Board.Renders()
	if len(rs) != 1 || rs[0].Msg == 0 || rs[0].By != 77 || rs[0].Chat != -100 || rs[0].ByName != "Repa" {
		t.Fatalf("pedido guardado: %+v", rs)
	}
	msgs := ft.sentTo(-100)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Bang em aliado") || !strings.Contains(msgs[0], "pedido por Repa") || !strings.Contains(msgs[0], "Na fila: 1º") {
		t.Fatalf("mensagem da barra: %q", msgs)
	}
	if toast := b.lancesCallback(ctx, q, "p:"+lanceMatch+":1", v); !strings.Contains(toast, "já pediu") {
		t.Fatalf("pedido repetido: %q", toast)
	}
	// O gravador começa: a barra mostra a etapa.
	b.Board.SetStatus(clipper.Status{At: time.Now(), RenderSecs: 240, Job: &clipper.Progress{Key: rs[0].Key, Stage: "gravando", Pct: 55}})
	st, _ := b.Board.Status()
	if got := b.renderText(rs[0], st, b.Board.Pending(), time.Now(), v); !strings.Contains(got, "Gravando") || !strings.Contains(got, "▰▰▰▰▰▱▱▱▱▱ 55%") {
		t.Fatalf("barra gravando:\n%s", got)
	}
	// O clipe chega: a barra fecha e o vídeo vai no grupo.
	c, err := b.Subs.Add(subs.Clip{Title: rs[0].Title, SteamID: "2", Source: subs.SourceBNF, Key: rs[0].Key}, bytes.NewReader(mp4Head()), 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b.Subs.Update(c.ID, func(x *subs.Clip) { x.TGFile, x.TGThumb = "file-do-telegram", true }) // já subiu uma vez
	done, _ := b.Board.Finish(rs[0].Key, c.ID, "", time.Now())
	b.RenderDone(done, c)
	ft.mu.Lock()
	edits, sent := ft.edits, ft.sent
	ft.mu.Unlock()
	if len(edits) == 0 || !strings.Contains(edits[len(edits)-1]["text"].(string), "Pronto") {
		t.Fatalf("a barra não fechou: %+v", edits)
	}
	last := sent[len(sent)-1]
	if last["_video"] != true || !strings.Contains(last["text"].(string), "pedido por Repa") {
		t.Fatalf("o vídeo não chegou: %+v", last)
	}
	// Pedir de novo o que já está gravado manda na hora, sem fila.
	if toast := b.lancesCallback(ctx, q, "p:"+lanceMatch+":1", v); !strings.Contains(toast, "já tava gravado") {
		t.Fatalf("lance pronto: %q", toast)
	}
}

// O clipe do gravador vem com o botão dos outros lances da partida. No Telegram ele abre a lista
// numa mensagem nova, sem apagar o vídeo.
func TestClipButtonOpensMatch(t *testing.T) {
	b, ft, v := lancesBot(t)
	c := subs.Clip{ID: "abc", Source: subs.SourceBNF, Key: lanceMatch + ":1:r3:100"}
	kb := b.clipKB(c)
	if len(kb) != 1 || kb[0][0].Data != "L:o:"+lanceMatch || !strings.Contains(kb[0][0].Text, "Outros 2 lances") {
		t.Fatalf("botão: %+v", kb)
	}
	if kb := b.clipKB(subs.Clip{Key: lanceMatch + ":1:r3:100"}); kb != nil {
		t.Fatalf("clipe manual com botão: %+v", kb)
	}
	if kb := b.clipKB(subs.Clip{Source: subs.SourceBNF, Key: "CSGO-outra:1:r1:1"}); kb != nil {
		t.Fatalf("partida sem catálogo com botão: %+v", kb)
	}
	q := &CallbackQuery{ID: "q", From: &User{ID: 77, FirstName: "Repa"},
		Message: &Message{MessageID: 9, Chat: Chat{ID: 42, Type: "private"}, Video: &File{FileID: "v"}}}
	b.lancesCallback(context.Background(), q, "o:"+lanceMatch, v)
	ft.mu.Lock()
	deleted, sent := ft.deleted, ft.sent
	ft.mu.Unlock()
	if deleted != 0 || len(sent) != 1 || !strings.Contains(sent[0]["text"].(string), "Mirage") {
		t.Fatalf("apagou %d, mandou %+v", deleted, sent)
	}
	// No Discord o mesmo botão abre a partida (só para quem clicou).
	if o := b.discordButton("L:o:"+lanceMatch, v); !strings.Contains(o.Text, "Mirage") {
		t.Fatalf("discord: %q", o.Text)
	}
}

func TestRenderTextStates(t *testing.T) {
	b, _, v := lancesBot(t)
	r := clipper.Render{Key: "k", Title: "Mirage AK-47 3K", Steam64: "1", ByName: "Zuza", State: clipper.RenderWait}
	now := time.Now()
	if got := b.renderText(r, clipper.Status{}, nil, now, v); !strings.Contains(got, "desligado") {
		t.Fatalf("gravador sem notícia:\n%s", got)
	}
	if got := b.renderText(r, clipper.Status{At: now, Busy: "Sunshine"}, []clipper.Render{r}, now, v); !strings.Contains(got, "em uso") {
		t.Fatalf("máquina em uso:\n%s", got)
	}
	r.State, r.Err = clipper.RenderFailed, "a Valve já apagou a demo dessa partida"
	if got := b.renderText(r, clipper.Status{At: now}, nil, now, v); !strings.Contains(got, "Não deu: a Valve já apagou") {
		t.Fatalf("falha:\n%s", got)
	}
}

// mp4Head é o começo de um MP4 que passa no teste de tipo da loja.
func mp4Head() []byte {
	return append(append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), bytes.Repeat([]byte{1}, 400)...)
}
