package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func TestSendClipDMsTheVideo(t *testing.T) {
	var got struct {
		chat, caption string
		video         []byte
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/sendVideo") {
			t.Errorf("método %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		got.chat, got.caption = r.FormValue("chat_id"), r.FormValue("caption")
		f, _, err := r.FormFile("video")
		if err != nil {
			t.Fatal(err)
		}
		got.video, _ = io.ReadAll(f)
		io.WriteString(w, `{"ok":true,"result":{"video":{"file_id":"FILE123"}}}`)
	}))
	defer srv.Close()
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	video := append(append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), bytes.Repeat([]byte{3}, 500)...)
	c, err := st.Add(subs.Clip{Title: "Mirage 4K <AK>", SteamID: "76561198000000001", Source: subs.SourceBNF, Key: "match1:x:r4-6"}, bytes.NewReader(video), subs.MaxVideo, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, Subs: st, Site: "https://bnf.test"}
	links := map[string]string{"76561198000000001": "424242"}
	b.links.Store(&links)

	if err := b.SendClip(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if got.chat != "424242" || !bytes.Equal(got.video, video) || !strings.Contains(got.caption, "Mirage 4K &lt;AK&gt;") || !strings.Contains(got.caption, "https://bnf.test/clips#m-"+c.ID) {
		t.Fatalf("chat %q, %d bytes, legenda %q", got.chat, len(got.video), got.caption)
	}
	if x, _ := st.Get(c.ID); x.TGFile != "FILE123" {
		t.Fatalf("file_id não guardado: %+v", x)
	}

	// Quem não se ligou à bot não recebe nada.
	got.chat = ""
	c.SteamID = "76561198000000002"
	if err := b.SendClip(context.Background(), c); err != nil || got.chat != "" {
		t.Fatalf("mandou sem vínculo: %v %q", err, got.chat)
	}
}

// Jogada da partida e MVP da matilha: o dono recebe no privado (sobe o arquivo), o admin
// recebe a revisão e a Central do Abalo recebe o post beta no tópico, os dois pelo file_id.
func TestPostFeatureNaCentral(t *testing.T) {
	type sent struct{ method, chat, thread, caption, video string }
	var calls []sent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var s sent
		s.method = r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			r.ParseMultipartForm(1 << 20)
			s.chat, s.thread, s.caption, s.video = r.FormValue("chat_id"), r.FormValue("message_thread_id"), r.FormValue("caption"), "upload"
		} else {
			var p map[string]any
			json.NewDecoder(r.Body).Decode(&p)
			s.chat, s.caption = fmt.Sprint(p["chat_id"]), fmt.Sprint(p["caption"])
			s.thread, s.video = fmt.Sprint(p["message_thread_id"]), fmt.Sprint(p["video"])
		}
		calls = append(calls, s)
		io.WriteString(w, `{"ok":true,"result":{"message_id":1,"video":{"file_id":"FILE9"}}}`)
	}))
	defer srv.Close()
	st, err := subs.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	video := append(append([]byte{0, 0, 0, 0x18}, []byte("ftypisom")...), bytes.Repeat([]byte{3}, 500)...)
	c, err := st.Add(subs.Clip{Title: "Inferno AWP 3K", SteamID: "76561198000000001", Source: subs.SourceBNF, Key: "m:x:r4-6",
		Map: "Inferno", Feature: []string{"jogada", "mvp"}, Stats: "25-14 · 48% HS"}, bytes.NewReader(video), subs.MaxVideo, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tg := NewTelegram("token-teste")
	tg.BaseURL = srv.URL
	b := &Bot{TG: tg, Subs: st, Site: "https://bnf.test", Admins: map[int64]bool{266: true}, Log: slog.New(slog.DiscardHandler), state: NewState()}
	b.state.Abalo = &Dest{Chat: -100, Thread: 86810}
	links := map[string]string{"76561198000000001": "424242"}
	b.links.Store(&links)
	ctx := context.Background()
	b.SendClip(ctx, c)
	b.ReviewClip(ctx, c)
	b.PostFeature(ctx, c)
	if len(calls) != 3 {
		t.Fatalf("%d envios: %+v", len(calls), calls)
	}
	if calls[0].chat != "424242" || calls[0].video != "upload" {
		t.Fatalf("dono: %+v", calls[0])
	}
	if r := calls[1]; r.chat != "266" || r.video != "FILE9" || !strings.Contains(r.caption, "Revisão") || !strings.Contains(r.caption, "Central") {
		t.Fatalf("revisão: %+v", r)
	}
	p := calls[2]
	if p.chat != "-100" || p.thread != "86810" || p.video != "FILE9" {
		t.Fatalf("central: %+v", p)
	}
	for _, want := range []string{"BETA", "JOGADA DA PARTIDA", "MVP DA MATILHA", "25-14 · 48% HS", "Inferno"} {
		if !strings.Contains(p.caption, want) {
			t.Fatalf("central sem %q: %s", want, p.caption)
		}
	}

	// Clipe comum não vai para a Central.
	calls = nil
	c.Feature = nil
	b.PostFeature(ctx, c)
	if len(calls) != 0 {
		t.Fatalf("postou clipe comum: %+v", calls)
	}
	// Mas vai quando alguém pede (gravador com -postar), com quem fez e o lance.
	b.PostClip(ctx, c)
	if len(calls) != 1 || calls[0].chat != "-100" || calls[0].thread != "86810" ||
		!strings.Contains(calls[0].caption, "BETA") || !strings.Contains(calls[0].caption, "Inferno AWP 3K") {
		t.Fatalf("postar: %+v", calls)
	}
}
