package clipper

import (
	"errors"
	"testing"
	"time"
)

func TestBoardRequestsAndWait(t *testing.T) {
	b := OpenBoard(t.TempDir())
	now := time.Now()
	const me = "76561198000000001"
	code := "CSGO-abcde-fhijk-mnopq-rstuv-wxyz2"
	if _, ok := b.Status(); ok {
		t.Fatal("status sem o gravador mandar")
	}
	if added, err := b.Request(me, code, now); !added || err != nil {
		t.Fatal(added, err)
	}
	if added, _ := b.Request(me, code, now); added {
		t.Fatal("pedido repetido")
	}
	if _, err := b.Request(me, "CSGO-x", now); !errors.Is(err, ErrBadShare) {
		t.Fatal(err)
	}
	if len(b.Requests()) != 1 {
		t.Fatal(b.Requests())
	}
	// O gravador pegou o pedido: sai da lista.
	st := Status{At: now, AvgSecs: 300, Current: "CSGO-other", Queue: []QueueJob{{Code: "CSGO-other"}, {Code: code, Steam64: me}}}
	if err := b.SetStatus(st); err != nil {
		t.Fatal(err)
	}
	if len(b.Requests()) != 0 {
		t.Fatalf("pedido ficou: %+v", b.Requests())
	}
	got, _ := b.Status()
	pos, eta, ok := got.Wait(code)
	if !ok || pos != 1 || eta != 150*time.Second+300*time.Second {
		t.Fatalf("espera: %d %v %v", pos, eta, ok)
	}
	got.Queue, got.History = nil, []DoneJob{{Code: code}}
	b.SetStatus(got)
	if _, err := b.Request(me, code, now); !errors.Is(err, ErrDone) {
		t.Fatalf("já feita: %v", err)
	}
	for i := range MaxRequests {
		c := "CSGO-abcde-fhijk-mnopq-rstuv-wxyz" + string("3456789"[i])
		if _, err := b.Request(me, c, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Request(me, "CSGO-abcde-fhijk-mnopq-rstuv-wxyzA", now); !errors.Is(err, ErrTooMany) {
		t.Fatalf("limite: %v", err)
	}
}
