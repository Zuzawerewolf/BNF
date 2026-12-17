package hud

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCaptureTagsFrame(t *testing.T) {
	frame := "a_p00_0001.jpg"
	c, err := Listen("127.0.0.1:0", func() string { return frame })
	if err != nil {
		t.Fatal(err)
	}
	rec := &fakeWriter{h: http.Header{}}
	req, _ := http.NewRequest(http.MethodPost, "/gsi", strings.NewReader(`{"map":{"name":"de_anubis"}}`))
	c.ServeHTTP(rec, req)
	frame = "a_p00_0002.jpg"
	req, _ = http.NewRequest(http.MethodPost, "/gsi", strings.NewReader(`nao é json`))
	c.ServeHTTP(rec, req)
	posts := c.Close()
	if len(posts) != 1 || posts[0].Frame != "a_p00_0001.jpg" || !strings.Contains(string(posts[0].Body), "de_anubis") {
		t.Fatalf("%+v", posts)
	}
}

type fakeWriter struct {
	h    http.Header
	code int
}

func (f *fakeWriter) Header() http.Header         { return f.h }
func (f *fakeWriter) Write(b []byte) (int, error) { return len(b), nil }
func (f *fakeWriter) WriteHeader(c int)           { f.code = c }

func body(s string) json.RawMessage { return json.RawMessage(`{"s":"` + s + `"}`) }

func TestPick(t *testing.T) {
	posts := []Post{
		{Frame: "a_p00_0003.jpg", Body: body("velho")}, // de outra tomada
		{Frame: "b_p00_0002.jpg", Body: body("1")},
		{Frame: "b_p00_0002.jpg", Body: body("2")},
		{Frame: "b_p00_0005.jpg", Body: body("3")},
		{Frame: "b_p00_0006.jpg", Body: body("3")}, // igual: não vira estado novo
		{Frame: "b_p00_0009.jpg", Body: body("4")},
	}
	var frames []string
	for i := 1; i <= 10; i++ {
		frames = append(frames, "b_p00_"+pad(i)+".jpg")
	}
	states, idx := Pick(posts, "b_p00_", frames, 1)
	var got []string
	for _, s := range states {
		got = append(got, string(s))
	}
	if strings.Join(got, ",") != `{"s":"1"},{"s":"2"},{"s":"3"},{"s":"4"}` {
		t.Fatalf("estados: %v", got)
	}
	// quadro 1 (antes do primeiro post) fica com o primeiro; 2-4 com o "2"; 5-8 com o "3"; 9-10 com o "4".
	want := []int{0, 1, 1, 1, 2, 2, 2, 2, 3, 3}
	for i := range want {
		if idx[i] != want[i] {
			t.Fatalf("idx %v, queria %v", idx, want)
		}
	}
	// Trocando só a cada 4 quadros: o estado novo espera o quadro 1, 5 ou 9 (índices 0, 4, 8).
	states, idx = Pick(posts, "b_p00_", frames, 4)
	if len(states) != 3 || idx[3] != 0 || idx[4] != 1 || idx[8] != 2 {
		t.Fatalf("every 4: %d estados, idx %v", len(states), idx)
	}
	if s, _ := Pick(posts, "c_p00_", frames, 1); s != nil {
		t.Fatal("tomada sem post tinha que dar nil")
	}
}

func pad(i int) string {
	s := "000" + string(rune('0'+i%10))
	if i >= 10 {
		s = "00" + string(rune('0'+i/10)) + string(rune('0'+i%10))
	}
	return s
}
