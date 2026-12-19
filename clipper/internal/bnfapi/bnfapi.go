// Package bnfapi fala com a API /api/clipper do site da BNF: quem tem código de partida, a
// matilha inteira, o avanço do último código e o envio do clipe gravado.
package bnfapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"time"
)

type Player struct {
	Steam64 string `json:"steam64"`
	Name    string `json:"name"`
	Auth    string `json:"auth,omitempty"`
	Known   string `json:"known,omitempty"`
}

type Players struct {
	Players  []Player  `json:"players"`
	Pack     []Player  `json:"pack"`
	Requests []Request `json:"requests"`
	// Renders são os lances do catálogo que alguém pediu pela bot, na ordem do pedido.
	Renders []Render `json:"renders"`
}

// Render é um lance pedido: a chave dele no catálogo, o código e o id da partida.
type Render struct {
	Key   string `json:"key"`
	Code  string `json:"code"`
	Match string `json:"match"`
}

// Catalog é a lista inteira de lances de uma partida, para a matilha escolher pela bot.
type Catalog struct {
	Match    string    `json:"match"` // id da partida nas chaves dos lances
	Code     string    `json:"code"`
	Map      string    `json:"map"`
	PlayedAt time.Time `json:"played_at,omitzero"`
	Rounds   int       `json:"rounds"`
	// Players é quantos jogaram (4 é Parceiros); Pack, quem da matilha estava.
	Players int             `json:"players"`
	Pack    []string        `json:"pack"`
	Moments []CatalogMoment `json:"moments"`
}

type CatalogMoment struct {
	Key     string   `json:"key"`
	Steam64 string   `json:"steam64"`
	Round   int      `json:"round"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags,omitempty"`
	Kind    string   `json:"kind,omitempty"` // "vacilo" ou vazio
	Kills   int      `json:"kills"`
	Score   float64  `json:"score"`
	Secs    float64  `json:"secs"`
}

// Progress é o que o gravador está fazendo agora, para a barra de progresso.
type Progress struct {
	Key   string  `json:"key,omitempty"` // lance pedido; vazio na partida automática
	Code  string  `json:"code"`
	Stage string  `json:"stage"` // baixando, lendo, abrindo, gravando, enviando
	Pct   float64 `json:"pct"`   // 0 a 100
}

// Request é uma partida que alguém pediu pela bot (/gravar).
type Request struct {
	Steam64 string `json:"steam64"`
	Code    string `json:"code"`
}

// Status é o quadro do gravador que vai para o site (o mesmo formato do clipper.Status de lá):
// a fila, as últimas feitas e a média por partida, para o /fila da bot.
type Status struct {
	Busy    string     `json:"busy,omitempty"`
	AvgSecs float64    `json:"avg_secs,omitempty"`
	Current string     `json:"current,omitempty"`
	Queue   []QueueJob `json:"queue"`
	History []DoneJob  `json:"history"`
	Job     *Progress  `json:"job,omitempty"`
	// RenderSecs é quanto um lance pedido leva em média, de pegar a demo a mandar.
	RenderSecs float64 `json:"render_secs,omitempty"`
}

type QueueJob struct {
	Code    string    `json:"code"`
	Steam64 string    `json:"steam64"`
	Found   time.Time `json:"found"`
	Tries   int       `json:"tries,omitempty"`
	LastErr string    `json:"last_err,omitempty"`
}

type DoneJob struct {
	Code    string    `json:"code"`
	Steam64 string    `json:"steam64"`
	At      time.Time `json:"at"`
	Clips   int       `json:"clips"`
	Failed  bool      `json:"failed,omitempty"`
}

// Meta acompanha o vídeo no envio (o mesmo formato do web.ClipMeta do site).
type Meta struct {
	Key      string    `json:"key"`
	Steam64  string    `json:"steam64"`
	Title    string    `json:"title"`
	Map      string    `json:"map,omitempty"`
	PlayedAt time.Time `json:"played_at,omitzero"`
	// Replace troca o vídeo do lance que já está no site.
	Replace bool `json:"replace,omitempty"`
	// Feature marca a jogada da partida ("jogada") e o melhor lance do MVP da matilha
	// ("mvp"); Stats é a linha de números do MVP. A bot posta esses na Central do Abalo.
	Feature []string `json:"feature,omitempty"`
	Stats   string   `json:"stats,omitempty"`
	// Post pede para a bot postar o clipe na Central do Abalo assim que ele chega.
	Post bool `json:"post,omitempty"`
	// Request diz que o lance foi pedido pela bot: vai para quem pediu, não sai como clipe novo.
	Request bool `json:"request,omitempty"`
}

type Client struct {
	Site  string
	Token string
	HTTP  *http.Client
}

func New(site, token string) *Client {
	return &Client{Site: site, Token: token, HTTP: &http.Client{Timeout: 10 * time.Minute}}
}

// ErrStatus é uma resposta de erro do site.
type ErrStatus struct {
	Code int
	Msg  string
}

func (e *ErrStatus) Error() string { return fmt.Sprintf("site: HTTP %d: %s", e.Code, e.Msg) }

// Retry diz se vale tentar de novo mais tarde (site acordando, réplica, rede).
func Retry(err error) bool {
	var e *ErrStatus
	if errors.As(err, &e) {
		return e.Code >= 500 || e.Code == http.StatusTooManyRequests
	}
	return err != nil
}

func (c *Client) do(req *http.Request, out any) error {
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("User-Agent", "bnf-clipper")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		var e struct{ Error string }
		json.Unmarshal(raw, &e)
		return &ErrStatus{Code: res.StatusCode, Msg: e.Error}
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Site+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

// Players lê quem tem código e a matilha.
func (c *Client) Players(ctx context.Context) (Players, error) {
	var out Players
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Site+"/api/clipper/players", nil)
	if err != nil {
		return out, err
	}
	return out, c.do(req, &out)
}

// Advance anota que a partida "to" (a seguinte a "from") já foi tratada.
func (c *Client) Advance(ctx context.Context, steam64, from, to string) error {
	return c.post(ctx, "/api/clipper/advance", map[string]string{"steam64": steam64, "from": from, "to": to}, nil)
}

// Status manda o quadro do gravador.
func (c *Client) Status(ctx context.Context, st Status) error {
	return c.post(ctx, "/api/clipper/status", st, nil)
}

// SendCatalog manda o catálogo de lances de uma partida.
func (c *Client) SendCatalog(ctx context.Context, cat Catalog) error {
	return c.post(ctx, "/api/clipper/catalog", cat, nil)
}

// RenderFailed avisa que um lance pedido não deu para gravar.
func (c *Client) RenderFailed(ctx context.Context, key, reason string) error {
	return c.post(ctx, "/api/clipper/render-failed", map[string]string{"key": key, "reason": reason}, nil)
}

// Broken avisa que a Steam recusou o código de alguém; o site para de mandar esse código.
func (c *Client) Broken(ctx context.Context, steam64, reason string) error {
	return c.post(ctx, "/api/clipper/broken", map[string]string{"steam64": steam64, "reason": reason}, nil)
}

// Upload manda o clipe. Lance repetido (mesma Key) volta sem erro, com duplicate.
func (c *Client) Upload(ctx context.Context, m Meta, videoPath string) (id, url string, duplicate bool, err error) {
	f, err := os.Open(videoPath)
	if err != nil {
		return "", "", false, err
	}
	defer f.Close()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		mf, err := mw.CreateFormField("meta")
		if err == nil {
			err = json.NewEncoder(mf).Encode(m)
		}
		if err == nil {
			var vf io.Writer
			vf, err = mw.CreateFormFile("video", "clip.mp4")
			if err == nil {
				_, err = io.Copy(vf, f)
			}
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Site+"/api/clipper/clips", pr)
	if err != nil {
		return "", "", false, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var out struct {
		ID        string `json:"id"`
		URL       string `json:"url"`
		Duplicate bool   `json:"duplicate"`
	}
	err = c.do(req, &out)
	return out.ID, out.URL, out.Duplicate, err
}
