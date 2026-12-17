package web

import (
	"fmt"
	"testing"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/subs"
)

func TestHomeClipsNewestBNFOnly(t *testing.T) {
	now := time.Now()
	var list []subs.Clip
	for i := range HomeMax + 2 {
		list = append(list, subs.Clip{ID: fmt.Sprint("b", i), Source: subs.SourceBNF, File: "x.mp4", CreatedAt: now.Add(time.Duration(i) * time.Minute)})
	}
	list = append(list,
		subs.Clip{ID: "galera", File: "y.mp4", CreatedAt: now.Add(time.Hour)},                               // mandado à mão
		subs.Clip{ID: "link", Source: subs.SourceBNF, Link: "https://x", CreatedAt: now.Add(2 * time.Hour)}, // sem vídeo
	)
	got := pageData{Subs: list}.HomeClips()
	if len(got) != HomeMax || got[0].ID != fmt.Sprint("b", HomeMax+1) || got[HomeMax-1].ID != "b2" {
		var ids []string
		for _, c := range got {
			ids = append(ids, c.ID)
		}
		t.Fatalf("%v", ids)
	}
}
