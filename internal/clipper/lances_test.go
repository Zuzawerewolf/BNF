package clipper

import (
	"testing"
	"time"
)

func TestRenders(t *testing.T) {
	b := OpenBoard(t.TempDir())
	now := time.Now()
	c := Catalog{Match: "CSGO-a", Code: "CSGO-a", Map: "de_mirage", Players: 10,
		Moments: []Moment{{Key: "CSGO-a:1:r3:100", Steam64: "1", Title: "Mirage AK-47 3K", Kills: 3},
			{Key: "CSGO-a:2:r5:900", Steam64: "2", Title: "Mirage Bang em aliado", Kind: KindFail}}}
	if err := b.SetCatalog(c, now); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddRender(Render{Match: "CSGO-a", Key: "nada", By: 7}, now); err != ErrNoMoment {
		t.Fatalf("pedido de lance que não existe: %v", err)
	}
	r1, err := b.AddRender(Render{Match: "CSGO-a", Key: "CSGO-a:2:r5:900", By: 7, Chat: -100}, now)
	if err != nil || r1.Title != "Mirage Bang em aliado" || r1.Code != "CSGO-a" || r1.Steam64 != "2" {
		t.Fatalf("pedido: %+v %v", r1, err)
	}
	b.AddRender(Render{Match: "CSGO-a", Key: "CSGO-a:2:r5:900", By: 8}, now) // o mesmo, por outra pessoa
	b.AddRender(Render{Match: "CSGO-a", Key: "CSGO-a:1:r3:100", By: 8}, now) // outro lance
	pend := b.Pending()
	if len(pend) != 2 || pend[0].Key != "CSGO-a:2:r5:900" {
		t.Fatalf("fila do gravador: %+v", pend)
	}
	st := Status{RenderSecs: 300}
	if pos, job, eta := st.RenderWait(pend, "CSGO-a:1:r3:100"); pos != 2 || job != nil || eta != 10*time.Minute {
		t.Fatalf("espera sem nada gravando: %d %v %s", pos, job, eta)
	}
	st.Job = &Progress{Key: "CSGO-a:2:r5:900", Stage: "gravando", Pct: 50}
	if pos, job, eta := st.RenderWait(pend, "CSGO-a:2:r5:900"); pos != 0 || job == nil || eta != 150*time.Second {
		t.Fatalf("gravando: %d %v %s", pos, job, eta)
	}
	if pos, _, eta := st.RenderWait(pend, "CSGO-a:1:r3:100"); pos != 1 || eta != 450*time.Second {
		t.Fatalf("próximo: %d %s", pos, eta)
	}
	done, err := b.Finish("CSGO-a:2:r5:900", "abc", "", now)
	if err != nil || len(done) != 2 || done[0].Clip != "abc" || done[0].State != RenderDone {
		t.Fatalf("fechou %+v %v", done, err)
	}
	if again, _ := b.Finish("CSGO-a:2:r5:900", "abc", "", now); len(again) != 0 {
		t.Fatal("fechou duas vezes")
	}
	if len(b.Pending()) != 1 {
		t.Fatal("o pronto continuou na fila")
	}
	for range MaxRenders {
		b.AddRender(Render{Match: "CSGO-a", Key: "CSGO-a:1:r3:100", By: 9}, now)
	}
	if _, err := b.AddRender(Render{Match: "CSGO-a", Key: "CSGO-a:1:r3:100", By: 9}, now); err != ErrTooManyWait {
		t.Fatalf("passou do limite: %v", err)
	}
}

func TestCatalogKeepsNewest(t *testing.T) {
	b := OpenBoard(t.TempDir())
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := range MaxCatalogs + 5 {
		b.SetCatalog(Catalog{Match: string(rune('a'+i%26)) + string(rune('a'+i/26)), PlayedAt: base.Add(time.Duration(i) * time.Hour)}, base)
	}
	list := b.Catalogs()
	if len(list) != MaxCatalogs || !list[0].PlayedAt.Equal(base.Add(time.Duration(MaxCatalogs+4)*time.Hour)) {
		t.Fatalf("guardou %d, o primeiro é %s", len(list), list[0].PlayedAt)
	}
	b.SetCatalog(Catalog{Match: list[0].Match, PlayedAt: list[0].PlayedAt, Map: "de_nuke"}, base)
	if l := b.Catalogs(); len(l) != MaxCatalogs || l[0].Map != "de_nuke" {
		t.Fatal("a mesma partida duplicou em vez de trocar")
	}
}
