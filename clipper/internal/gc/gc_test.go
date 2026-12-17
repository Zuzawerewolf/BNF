package gc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestHelperProcess faz o papel do resolve.js quando o teste o chama de novo com GC_HELPER.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("GC_HELPER")
	if mode == "" {
		return
	}
	defer os.Exit(0)
	if mode == "die" {
		os.Exit(3)
	}
	fmt.Println(`{"ready":true}`)
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req struct {
			ID   int
			Code string
		}
		json.Unmarshal(sc.Bytes(), &req)
		switch req.Code {
		case "CSGO-old":
			fmt.Printf(`{"id":%d,"error":"a partida não tem demo (expirou)"}`+"\n", req.ID)
		case "CSGO-crash":
			os.Exit(1)
		default:
			fmt.Println(`{"id":999,"url":"http://errado"}`) // resposta de outro pedido: ignora
			fmt.Printf(`{"id":%d,"url":"http://replay1.valve.net/730/%s.dem.bz2","matchid":"42","matchtime":1734400000}`+"\n", req.ID, req.Code)
		}
	}
}

func helper(mode string) *Resolver {
	return &Resolver{
		Cmd:   []string{os.Args[0], "-test.run=^TestHelperProcess$"},
		Env:   []string{"GC_HELPER=" + mode},
		Ready: 10 * time.Second,
	}
}

func TestResolve(t *testing.T) {
	r := helper("ok")
	defer r.Close()
	ctx := context.Background()
	for _, code := range []string{"CSGO-a", "CSGO-b"} {
		res, err := r.Resolve(ctx, code)
		if err != nil {
			t.Fatal(err)
		}
		if res.URL != "http://replay1.valve.net/730/"+code+".dem.bz2" || res.MatchID != "42" || res.MatchTime.Unix() != 1734400000 {
			t.Fatalf("%+v", res)
		}
	}
	if _, err := r.Resolve(ctx, "CSGO-old"); !errors.Is(err, ErrNoDemo) {
		t.Fatalf("esperava ErrNoDemo, veio %v", err)
	}
	// Se o processo cai, o pedido falha e o próximo sobe outro.
	if _, err := r.Resolve(ctx, "CSGO-crash"); err == nil {
		t.Fatal("esperava erro com o processo caído")
	}
	if _, err := r.Resolve(ctx, "CSGO-c"); err != nil {
		t.Fatalf("não subiu de novo: %v", err)
	}
}

func TestResolveNeverReady(t *testing.T) {
	r := helper("die")
	defer r.Close()
	if _, err := r.Resolve(context.Background(), "CSGO-a"); err == nil {
		t.Fatal("esperava erro")
	}
}
