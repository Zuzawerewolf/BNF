package prices

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchConvertsToReais(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rates":
			w.Write([]byte(`{"USD":1,"BRL":5}`))
		case "/prices":
			w.Write([]byte(`{"AK-47 | Redline (Field-Tested)":{"starting_at":20,"suggested_price":null},"Sem preço":{"starting_at":null,"suggested_price":null},"Só sugerido":{"starting_at":null,"suggested_price":2}}`))
		}
	}))
	defer srv.Close()
	c := NewClient()
	c.PricesURL, c.RatesURL = srv.URL+"/prices", srv.URL+"/rates"
	tb, err := c.Fetch(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if tb.Price("AK-47 | Redline (Field-Tested)") != 100 || tb.Price("Só sugerido") != 10 || tb.Price("Sem preço") != 0 {
		t.Fatalf("tabela: %v", tb.BRL)
	}
}
