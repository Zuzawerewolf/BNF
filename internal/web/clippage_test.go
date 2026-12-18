package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Zuzawerewolf/BNF/internal/fake"
)

// A página do clipe tem as tags que fazem o Discord mostrar o player na conversa.
func TestClipPage(t *testing.T) {
	s, st, _ := clipperSite(t)
	meta := ClipMeta{Key: "match1:" + fake.ID(2) + ":r4-6", Steam64: fake.ID(2), Title: "Mirage <AK-47> 4K", Map: "de_mirage"}
	ct, body := clipBody(t, meta, mp4Bytes())
	if w := call(s, "POST", "/api/clipper/clips", testToken, ct, body); w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	c := st.List()[0]
	w := call(s, "GET", "/clipe/"+c.ID, "", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("página: %d", w.Code)
	}
	page := w.Body.String()
	for _, want := range []string{
		`<meta property="og:video" content="` + s.BaseURL + "/m/" + c.File + `">`,
		`<meta property="og:type" content="video.other">`,
		`<meta property="og:video:width" content="1920">`,
		`og:image`,
		"Mirage &lt;AK-47&gt; 4K",
		"direto pelo nosso bot oficial",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("sem %q:\n%s", want, page)
		}
	}
	if w := call(s, "GET", "/clipe/nao-existe", "", "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("clipe que não existe: %d", w.Code)
	}
}
