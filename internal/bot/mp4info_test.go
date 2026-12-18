package bot

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Os dois jeitos de MP4: moov no começo (faststart, o do gravador) e no fim (o padrão do ffmpeg
// e de muito celular).
func TestMP4Info(t *testing.T) {
	for _, name := range []string{"testdata/inicio.mp4", "testdata/fim.mp4"} {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		st, _ := f.Stat()
		v, err := mp4Info(f, st.Size())
		f.Close()
		if err != nil || v.W != 1920 || v.H != 1080 || v.Secs != 3 {
			t.Fatalf("%s: %+v %v", name, v, err)
		}
	}
}

// Vídeo por link: a bot lê o tamanho pelo Range e manda width e height no sendVideo.
func TestSendVideoLinkComTamanho(t *testing.T) {
	video := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "testdata/fim.mp4")
	}))
	defer video.Close()
	var got string
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer tg.Close()
	tc := &Telegram{BaseURL: tg.URL, HTTP: tg.Client(), Probe: true}
	if _, err := tc.SendOut(context.Background(), -100, Out{Text: "clipe", Video: video.URL + "/m/a.mp4"}, 0); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"width":"1920"`, `"height":"1080"`, `"duration":"3"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("sem %s: %s", want, got)
		}
	}
}
