package bot

import (
	"bytes"
	"context"
	"io"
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
