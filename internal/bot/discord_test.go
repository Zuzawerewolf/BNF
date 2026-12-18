package bot

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/fake"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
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
	// Sem o anexo (que entra no envio), o vídeo do site fica como a página do clipe; botão que o
	// Discord não trata (o horário do mix, o envio do Telegram) sai.
	m := b.discordMessage(Out{Text: "<b>oi</b>", Photo: "https://img/x.png", Video: "https://bnf.test/m/abc123.mp4",
		KB: Keyboard{{{Text: "No site", URL: "https://bnf.test"}, {Text: "Hora", Data: "m:x:hr"}, {Text: "Enviar", Data: "c:enviar"}, {Text: "Top", Data: "c:top"}}}})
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

// dcCmd chama um comando do Discord como se alguém tivesse digitado no canal ch.
func dcCmd(b *Bot, cmd, arg, user, ch string, v *stats.View) Out {
	args := map[string]string{}
	for _, o := range discordCommands {
		if o.Name == cmd && len(o.Options) > 0 {
			args[o.Options[0].Name] = arg
		}
	}
	i := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{ChannelID: ch}}
	return b.discordCommand(context.Background(), i, cmd, args, nil, dcUser(user, "Lobo"), v)
}

func TestDiscordCommands(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	b := &Bot{Site: "https://bnf.test", Log: slog.New(slog.DiscardHandler), state: NewState(), StatePath: t.TempDir() + "/bot.json"}
	b.view = v
	const u1, u2 = "123456789012345678", "223456789012345678"
	if o := dcCmd(b, "top", "", u1, "c1", v); o.Text == "" {
		t.Fatalf("top: %+v", o)
	}
	if o := dcCmd(b, "canal", "", u1, "c9", v); b.state.Discord.Channel != "c9" || o.Text == "" {
		t.Fatalf("canal: %+v %+v", o, b.state.Discord)
	}
	p := v.Players[0]
	if o := dcCmd(b, "eusou", p.Name, u1, "c9", v); b.state.Discord.Links[u1] != p.ID {
		t.Fatalf("eusou: %+v", o)
	}
	if o := dcCmd(b, "eusou", "ninguém-com-esse-nome", u2, "c9", v); !strings.Contains(o.Text, "Não achei") {
		t.Fatalf("eusou errado: %+v", o)
	}
	b.Board = clipper.OpenBoard(t.TempDir())
	if o := dcCmd(b, "fila", "", u2, "c9", v); !strings.Contains(o.Text, "/eusou") {
		t.Fatalf("fila sem vínculo: %+v", o)
	}
	if o := dcCmd(b, "gravar", "nada", u1, "c9", v); !strings.Contains(o.Text, "CSGO-") {
		t.Fatalf("gravar sem código: %+v", o)
	}
	// /assinar e /parar mexem só no canal onde foram mandados.
	dcCmd(b, "assinar", "", u1, "c2", v)
	if got := b.discordChannels(); !slices.Equal(got, []string{"c9", "c2"}) {
		t.Fatalf("canais: %v", got)
	}
	dcCmd(b, "parar", "", u1, "c9", v)
	if got := b.discordChannels(); !slices.Equal(got, []string{"c2"}) {
		t.Fatalf("canais depois do parar: %v", got)
	}
	// Os botões navegam como no Telegram.
	if o := b.discordButton("p:"+p.ID, v); !strings.Contains(o.Text, esc(p.Name)) {
		t.Fatalf("ficha: %+v", o)
	}
	if o := b.discordButton("c:ranks", v); len(o.KB) == 0 {
		t.Fatalf("ranks: %+v", o)
	}
	for _, c := range []string{"/canal", "/mix", "/enviar", "/configurar", "/overwatch"} {
		if !strings.Contains(b.discordHelp(), c) {
			t.Fatal("ajuda sem " + c)
		}
	}
}

// Quem é do Discord entra na lógica do Telegram com id negativo: o /eusou de lá vale para o
// mix, o cheater e o Overwatch, e o Telegram nunca recebe esse id.
func TestDiscordIdentity(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	b := &Bot{Site: "https://bnf.test", Log: slog.New(slog.DiscardHandler), state: NewState(), StatePath: t.TempDir() + "/bot.json"}
	b.view = v
	u := dcUser("123456789012345678", "Lobo")
	if !isDCUser(u.ID) || isDCUser(-1001621329992) || dcID(u.ID) != "123456789012345678" {
		t.Fatalf("id %d", u.ID)
	}
	if b.linkedSteam(u, v) != "" || b.markerFor(v, u) != nil {
		t.Fatal("sem /eusou não é ninguém")
	}
	p := v.Players[0]
	dcCmd(b, "eusou", p.Name, "123456789012345678", "c1", v)
	if b.linkedSteam(u, v) != p.ID || b.markerFor(v, u) == nil || b.mixPlayer(u, v).Steam != p.ID {
		t.Fatal("o /eusou do Discord não valeu")
	}
	tg := NewTelegram("x")
	tg.BaseURL = "http://127.0.0.1:1"
	if err := tg.Send(context.Background(), u.ID, "oi", 0); !errors.Is(err, errDiscordUser) {
		t.Fatalf("o Telegram recebeu o id do Discord: %v", err)
	}
	if got := mixMention(mix.Player{Name: "Lobo", TG: u.ID}); strings.Contains(got, "tg://") {
		t.Fatalf("menção: %q", got)
	}
}

// O /mix do Discord abre o mesmo lobby do grupo do Telegram: o cartão sai no grupo, quem clica
// no Telegram e quem clica no Discord caem na mesma lista.
func TestDiscordMixSameLobby(t *testing.T) {
	ft := &fakeTelegram{members: map[int64]string{}}
	b, _, _ := subBot(t, ft)
	ms, err := mix.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b.Mixes = ms
	b.state.Abalo = &Dest{Chat: -100}
	ctx := context.Background()
	v := b.currentView()
	o := dcCmd(b, "mix", "hoje 22h mirage", "123456789012345678", "c1", v)
	cur, ok := ms.Active(-100, time.Now().UTC())
	if !ok || len(cur.Players) != 1 || cur.Players[0].Name != "Lobo" || !isDCUser(cur.Players[0].TG) || cur.By != cur.Players[0].TG {
		t.Fatalf("mix do Discord: %+v %v %q", cur, ok, o.Text)
	}
	if card := ft.sentTo(-100); len(card) != 1 || !strings.Contains(card[0], "Lobo") {
		t.Fatalf("cartão no grupo: %q", card)
	}
	if b.state.Discord.Mixes[cur.ID].Channel != "c1" {
		t.Fatalf("o cartão do Discord vai para o canal do comando: %+v", b.state.Discord.Mixes)
	}
	// Alguém do Telegram entra pelo botão do grupo.
	b.handle(ctx, Update{CallbackQuery: &CallbackQuery{ID: "1", From: &User{ID: 7, FirstName: "Tele"}, Data: "m:" + cur.ID + ":in", Message: &Message{MessageID: cur.Msg, Chat: Chat{ID: -100, Type: "supergroup"}}}})
	// Outro do Discord entra pelo botão do canal; o primeiro sai.
	u2 := dcUser("223456789012345678", "Raposa")
	if o := b.dcAction(ctx, "m", cur.ID+":in", u2, v); o.Text != "Tá dentro" {
		t.Fatalf("entrar pelo Discord: %q", o.Text)
	}
	if o := b.dcAction(ctx, "m", cur.ID+":out", dcUser("123456789012345678", "Lobo"), v); o.Text != "Saiu da lista" {
		t.Fatalf("sair pelo Discord: %q", o.Text)
	}
	cur, _ = ms.Get(cur.ID)
	var names []string
	for _, p := range cur.Players {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"Tele", "Raposa"}) {
		t.Fatalf("lista: %v", names)
	}
	if o := b.dcAction(ctx, "m", cur.ID+":hr", u2, v); !strings.Contains(o.Text, "Telegram") {
		t.Fatalf("horário: %q", o.Text)
	}
	if kb := dcMixKB(Out{KB: Keyboard{{{Text: "a", Data: "m:x:in"}, {Text: "b", Data: "m:x:hr"}}}}).KB; len(kb[0]) != 1 {
		t.Fatalf("botão de horário ficou: %+v", kb)
	}
}

// O vídeo que não cabe no limite do Discord ganha uma cópia menor; a segunda vez sai da cópia.
func TestDiscordFit(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sem ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("sem ffprobe")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "grande.mp4")
	gen := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=60:d=3", "-f", "lavfi", "-i", "sine=d=3",
		"-c:v", "libx264", "-b:v", "8M", "-c:a", "aac", "-shortest", src)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg não gerou o vídeo de teste: %v %s", err, out)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, src)
	}))
	defer srv.Close()
	b := &Bot{Site: "https://bnf.test", Log: slog.New(slog.DiscardHandler), DiscordCacheDir: filepath.Join(dir, "cache")}
	const limit = 400_000
	path, err := b.discordFit(context.Background(), srv.URL+"/v.mp4", limit)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Size() > limit || fi.Size() == 0 {
		t.Fatalf("cópia %v %v", fi, err)
	}
	srv.Close()
	again, err := b.discordFit(context.Background(), srv.URL+"/v.mp4", limit)
	if err != nil || again != path {
		t.Fatalf("não usou a cópia: %q %v", again, err)
	}
	// Vídeo que já cabe (e o que não é do site) não passa pelo ffmpeg.
	if _, err := b.discordFit(context.Background(), "BAADfileid", limit); !errors.Is(err, errDCNoVideo) {
		t.Fatalf("file_id: %v", err)
	}
}

func TestDCPlan(t *testing.T) {
	for _, c := range []struct {
		sec         float64
		limit       int64
		height, fps int
	}{
		{17, 10_000_000, 720, 60},
		{60, 10_000_000, 432, 30},
		{30, 10_000_000, 540, 60},
		{17, 50_000_000, 1080, 60},
	} {
		h, kbps, fps := dcPlan(c.sec, c.limit, 1)
		if h != c.height || fps != c.fps {
			t.Errorf("%vs em %d: %dp%d a %d kbps", c.sec, c.limit, h, fps, kbps)
		}
		if bits := (float64(kbps) + 96) * 1000 * c.sec / 8; bits > float64(c.limit) {
			t.Errorf("%vs: %d kbps não cabe", c.sec, kbps)
		}
	}
}

// O clipe do gravador vira o cartão do Discord: quem fez com foto e ficha, o lance como
// título clicável, os destaques, mapa e data, e a página do clipe (com player) no conteúdo.
func TestDiscordClipCard(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	v := stats.Build(fake.New(t0).Snapshot(t0), t0)
	p := v.Players[0]
	b := &Bot{Site: "https://bnf.test", Log: slog.New(slog.DiscardHandler), state: NewState()}
	b.view = v
	c := subs.Clip{ID: "abc123", File: "abc123.mp4", SteamID: p.ID, Title: "Inferno AK-47 3K", Map: "de_inferno",
		PlayedAt: t0, Source: subs.SourceBNF, Feature: []string{"jogada"}}
	m := b.discordClipMessage(c)
	if m.Content != "https://bnf.test/clipe/abc123" {
		t.Fatalf("conteúdo %q", m.Content)
	}
	e := m.Embeds[0]
	if e.Title != "Inferno AK-47 3K" || e.URL != m.Content || e.Author == nil || e.Author.Name != p.Name || e.Author.URL != "https://bnf.test/player/"+p.ID {
		t.Fatalf("cartão %+v autor %+v", e, e.Author)
	}
	if !strings.Contains(e.Description, "JOGADA DA PARTIDA") || len(e.Fields) != 2 || e.Fields[0].Value != "Inferno" || e.Timestamp == "" {
		t.Fatalf("destaques %q campos %+v", e.Description, e.Fields)
	}
	row := m.Components[0].(discordgo.ActionsRow).Components
	if len(row) != 3 || row[1].(discordgo.Button).CustomID != "p:"+p.ID || row[2].(discordgo.Button).CustomID != "c:clips" {
		t.Fatalf("botões %+v", row)
	}
}

// O avatar embutido é um PNG quadrado (o Discord recorta em círculo).
func TestDiscordAvatarPNG(t *testing.T) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(avatarPNG))
	if err != nil || format != "png" || cfg.Width != cfg.Height || cfg.Width < 128 {
		t.Fatalf("avatar %v %q %v", cfg, format, err)
	}
	if len(avatarKey()) != 16 {
		t.Fatal(avatarKey())
	}
}
