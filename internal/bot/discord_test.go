package bot

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

func TestDiscordMarkdown(t *testing.T) {
	cases := map[string]string{
		"<b>Top</b> da <i>matilha</i>":                     "**Top** da *matilha*",
		`<a href="https://bnf.test/x">site</a> &amp; mais`: "[site](https://bnf.test/x) & mais",
		`<a href="tg://user?id=42">zuza</a> fez ACE`:       "zuza fez ACE",
		"<code>/rank aim</code> e x_y*z":                   "`/rank aim` e x\\_y\\*z",
		"1 &lt; 2":                                         "1 < 2",
	}
	for in, want := range cases {
		if got := discordMarkdown(in); got != want {
			t.Errorf("%q: veio %q, queria %q", in, got, want)
		}
	}
}

func TestDiscordMessage(t *testing.T) {
	b := &Bot{Site: "https://bnf.test"}
	// Vídeo do site vira a página do clipe (com player no Discord); botões de mix e envio saem.
	m := b.discordMessage(Out{Text: "<b>oi</b>", Photo: "https://img/x.png", Video: "https://bnf.test/m/abc123.mp4",
		KB: Keyboard{{{Text: "No site", URL: "https://bnf.test"}, {Text: "Mix", Data: "c:mix"}, {Text: "Top", Data: "c:top"}}}})
	if m.Content != "https://bnf.test/clipe/abc123" {
		t.Fatalf("conteúdo %q", m.Content)
	}
	if len(m.Embeds) != 1 || m.Embeds[0].Description != "**oi**" || m.Embeds[0].Image != nil {
		t.Fatalf("embed %+v", m.Embeds)
	}
	row := m.Components[0].(discordgo.ActionsRow).Components
	if len(row) != 2 || row[0].(discordgo.Button).URL != "https://bnf.test" || row[1].(discordgo.Button).CustomID != "c:top" {
		t.Fatalf("botões %+v", row)
	}
	if m.AllowedMentions == nil || len(m.AllowedMentions.Parse) != 0 {
		t.Fatal("não pode marcar @everyone")
	}
	// Sem vídeo, a foto vai no embed; file_id do Telegram não vira link.
	m = b.discordMessage(Out{Text: "x", Photo: "https://img/x.png", VideoFile: "BAAC"})
	if m.Content != "" || m.Embeds[0].Image == nil {
		t.Fatalf("%+v", m)
	}
}

// Muitos botões (a lista de ranks) cabem nos 5x5 do Discord.
func TestDiscordRowsLimit(t *testing.T) {
	var kb Keyboard
	for range 20 {
		kb = append(kb, []Button{{Text: "a", Data: "r:aim"}, {Text: "b", Data: "r:hs"}})
	}
	rows := discordRows(kb)
	if len(rows) != 5 {
		t.Fatalf("%d linhas", len(rows))
	}
	for _, r := range rows {
		if n := len(r.(discordgo.ActionsRow).Components); n > 5 {
			t.Fatalf("linha com %d", n)
		}
	}
}

func TestDiscordCommands(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	b := &Bot{Site: "https://bnf.test", Log: slog.New(slog.DiscardHandler), state: NewState(), StatePath: t.TempDir() + "/bot.json"}
	b.view = v
	if o := b.discordCommand("top", "", "u1", "c1", v); o.Text == "" {
		t.Fatalf("top: %+v", o)
	}
	if o := b.discordCommand("canal", "", "u1", "c9", v); b.state.Discord.Channel != "c9" || o.Text == "" {
		t.Fatalf("canal: %+v %+v", o, b.state.Discord)
	}
	p := v.Players[0]
	if o := b.discordCommand("eusou", p.Name, "u1", "c9", v); b.state.Discord.Links["u1"] != p.ID {
		t.Fatalf("eusou: %+v", o)
	}
	if o := b.discordCommand("eusou", "ninguém-com-esse-nome", "u2", "c9", v); !strings.Contains(o.Text, "Não achei") {
		t.Fatalf("eusou errado: %+v", o)
	}
	b.Board = clipper.OpenBoard(t.TempDir())
	if o := b.discordCommand("fila", "", "u2", "c9", v); !strings.Contains(o.Text, "/eusou") {
		t.Fatalf("fila sem vínculo: %+v", o)
	}
	// Os botões navegam como no Telegram.
	if o := b.discordButton("p:"+p.ID, v); !strings.Contains(o.Text, esc(p.Name)) {
		t.Fatalf("ficha: %+v", o)
	}
	if o := b.discordButton("c:ranks", v); len(o.KB) == 0 {
		t.Fatalf("ranks: %+v", o)
	}
	if !strings.Contains(b.discordHelp(), "/canal") {
		t.Fatal("ajuda sem /canal")
	}
}
