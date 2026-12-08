// Package prices traz o preço de mercado dos itens de CS2 para dar valor aos inventários.
//
// A Steam não deixa consultar preço em lote (o priceoverview dá 429 rápido), e a
// Skinport bloqueia servidor. A tabela pública do csgotrader espelha o menor preço
// à venda na Skinport, em dólar, numa chamada só; a taxa de câmbio vem dali também.
package prices

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	DefaultPricesURL = "https://prices.csgotrader.app/latest/skinport.json"
	DefaultRatesURL  = "https://prices.csgotrader.app/latest/exchange_rates.json"
)

// Table é a tabela de preços em reais.
type Table struct {
	BRL map[string]float64
	At  time.Time
}

// Price é o preço de um item em reais, ou 0 se não tem.
func (t *Table) Price(name string) float64 {
	if t == nil {
		return 0
	}
	return t.BRL[name]
}

type Client struct {
	PricesURL string
	RatesURL  string
	HTTP      *http.Client
}

func NewClient() *Client {
	return &Client{PricesURL: DefaultPricesURL, RatesURL: DefaultRatesURL, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func (c *Client) get(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("preços: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("preços %s: HTTP %d", url, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(out)
}

// Fetch baixa a tabela e converte para reais.
func (c *Client) Fetch(ctx context.Context, now time.Time) (*Table, error) {
	var rates map[string]float64
	if err := c.get(ctx, c.RatesURL, &rates); err != nil {
		return nil, err
	}
	brl := rates["BRL"]
	if brl <= 0 {
		return nil, fmt.Errorf("preços: sem taxa do real")
	}
	var raw map[string]struct {
		StartingAt *float64 `json:"starting_at"`
		Suggested  *float64 `json:"suggested_price"`
	}
	if err := c.get(ctx, c.PricesURL, &raw); err != nil {
		return nil, err
	}
	t := &Table{BRL: make(map[string]float64, len(raw)), At: now}
	for name, p := range raw {
		v := 0.0
		switch {
		case p.StartingAt != nil && *p.StartingAt > 0:
			v = *p.StartingAt
		case p.Suggested != nil && *p.Suggested > 0:
			v = *p.Suggested
		}
		if v > 0 {
			t.BRL[name] = v * brl
		}
	}
	if len(t.BRL) == 0 {
		return nil, fmt.Errorf("preços: tabela vazia")
	}
	return t, nil
}
