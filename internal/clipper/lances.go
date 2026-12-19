package clipper

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Lances pedidos. O gravador manda o catálogo de cada partida (todos os lances e os vacilos,
// DATA_DIR/lances.json); a matilha escolhe um pela bot e o pedido fica em DATA_DIR/renders.json
// até o clipe chegar. Vários podem pedir o mesmo lance: o gravador grava uma vez e todos recebem.

// Catalog é a lista de lances de uma partida.
type Catalog struct {
	Match    string    `json:"match"`
	Code     string    `json:"code"`
	Map      string    `json:"map"`
	PlayedAt time.Time `json:"played_at,omitzero"`
	Rounds   int       `json:"rounds"`
	Players  int       `json:"players"`
	Pack     []string  `json:"pack"`
	Moments  []Moment  `json:"moments"`
	At       time.Time `json:"at"` // quando chegou
}

// Moment é um lance do catálogo.
type Moment struct {
	Key     string   `json:"key"`
	Steam64 string   `json:"steam64"`
	Round   int      `json:"round"`
	Title   string   `json:"title"`
	Tags    []string `json:"tags,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Kills   int      `json:"kills"`
	Score   float64  `json:"score"`
	Secs    float64  `json:"secs"`
}

// KindFail é o vacilo: bang em aliado, kill em aliado, se matou.
const KindFail = "vacilo"

// Fail diz se o lance é vacilo.
func (m Moment) Fail() bool { return m.Kind == KindFail }

// When é a hora da partida: a da demo ou, sem ela, a de quando o catálogo chegou.
func (c Catalog) When() time.Time { return cmp.Or(c.PlayedAt, c.At) }

// Wingman diz se é Parceiros (2 contra 2).
func (c Catalog) Wingman() bool { return c.Players > 0 && c.Players <= 4 }

// Moment acha o lance pela chave.
func (c Catalog) Moment(key string) (Moment, bool) {
	for _, m := range c.Moments {
		if m.Key == key {
			return m, true
		}
	}
	return Moment{}, false
}

// Estados de um pedido.
const (
	RenderWait   = "fila"
	RenderDone   = "pronto"
	RenderFailed = "falhou"
)

// Render é um pedido de lance. Chat/Msg são a mensagem do Telegram com a barra (Thread é o
// tópico); DCChannel/DCMsg, a do Discord.
type Render struct {
	ID        string    `json:"id"`
	Key       string    `json:"key"`
	Match     string    `json:"match"`
	Code      string    `json:"code"`
	Title     string    `json:"title"`
	Steam64   string    `json:"steam64"`
	By        int64     `json:"by"`
	ByName    string    `json:"by_name,omitempty"`
	Chat      int64     `json:"chat,omitempty"`
	Thread    int64     `json:"thread,omitempty"`
	Msg       int64     `json:"msg,omitempty"`
	DCChannel string    `json:"dc_channel,omitempty"`
	DCMsg     string    `json:"dc_msg,omitempty"`
	At        time.Time `json:"at"`
	State     string    `json:"state"`
	Clip      string    `json:"clip,omitempty"`
	Err       string    `json:"err,omitempty"`
	Done      time.Time `json:"done,omitzero"`
}

const (
	// MaxCatalogs é quantas partidas o catálogo guarda (a demo some do disco do gravador antes).
	MaxCatalogs = 60
	// MaxRenders é quantos lances cada pessoa pode ter esperando.
	MaxRenders = 5
	// renderKeep é quanto tempo um pedido resolvido fica no arquivo.
	renderKeep = 3 * 24 * time.Hour
)

var (
	ErrNoMoment    = errors.New("esse lance não está mais no catálogo")
	ErrTooManyWait = errors.New("já tem lances demais pedidos")
)

func (b *Board) catalogPath() string { return filepath.Join(b.dir, "lances.json") }
func (b *Board) rendersPath() string { return filepath.Join(b.dir, "renders.json") }

func (b *Board) catalogsLocked() []Catalog {
	var out []Catalog
	if raw, err := os.ReadFile(b.catalogPath()); err == nil {
		json.Unmarshal(raw, &out)
	}
	return out
}

// SetCatalog guarda o catálogo de uma partida, no lugar do anterior da mesma partida.
func (b *Board) SetCatalog(c Catalog, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	c.At = now.UTC()
	list := slices.DeleteFunc(b.catalogsLocked(), func(x Catalog) bool { return x.Match == c.Match })
	list = append(list, c)
	slices.SortStableFunc(list, func(a, b Catalog) int { return b.When().Compare(a.When()) })
	if len(list) > MaxCatalogs {
		list = list[:MaxCatalogs]
	}
	return writeJSON(b.catalogPath(), list)
}

// Catalogs são as partidas com catálogo, da mais nova para a mais velha.
func (b *Board) Catalogs() []Catalog {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.catalogsLocked()
}

// Catalog acha o catálogo de uma partida.
func (b *Board) Catalog(match string) (Catalog, bool) {
	for _, c := range b.Catalogs() {
		if c.Match == match {
			return c, true
		}
	}
	return Catalog{}, false
}

func (b *Board) rendersLocked() []Render {
	var out []Render
	if raw, err := os.ReadFile(b.rendersPath()); err == nil {
		json.Unmarshal(raw, &out)
	}
	return out
}

func (b *Board) saveRenders(list []Render, now time.Time) error {
	list = slices.DeleteFunc(list, func(r Render) bool { return r.State != RenderWait && now.Sub(r.Done) > renderKeep })
	return writeJSON(b.rendersPath(), list)
}

// Renders são todos os pedidos guardados, na ordem em que chegaram.
func (b *Board) Renders() []Render {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rendersLocked()
}

// AddRender pede um lance do catálogo. Devolve o pedido guardado.
func (b *Board) AddRender(r Render, now time.Time) (Render, error) {
	c, ok := b.Catalog(r.Match)
	if !ok {
		return Render{}, ErrNoMoment
	}
	m, ok := c.Moment(r.Key)
	if !ok {
		return Render{}, ErrNoMoment
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.rendersLocked()
	mine := 0
	for _, x := range list {
		if x.State == RenderWait && x.By == r.By {
			mine++
		}
	}
	if r.By != 0 && mine >= MaxRenders {
		return Render{}, ErrTooManyWait
	}
	raw := make([]byte, 5)
	rand.Read(raw)
	r.ID, r.Code, r.Title, r.Steam64 = hex.EncodeToString(raw), c.Code, m.Title, m.Steam64
	r.At, r.State = now.UTC(), RenderWait
	return r, b.saveRenders(append(list, r), now)
}

// UpdateRender muda um pedido (a mensagem da barra, por exemplo).
func (b *Board) UpdateRender(id string, fn func(r *Render)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.rendersLocked()
	for i := range list {
		if list[i].ID == id {
			fn(&list[i])
			return writeJSON(b.rendersPath(), list)
		}
	}
	return ErrNoMoment
}

// Pending são os lances esperando, um por chave, na ordem do primeiro pedido. É a fila que o
// gravador segue.
func (b *Board) Pending() []Render {
	var out []Render
	seen := map[string]bool{}
	for _, r := range b.Renders() {
		if r.State == RenderWait && !seen[r.Key] {
			seen[r.Key] = true
			out = append(out, r)
		}
	}
	return out
}

// Finish fecha todos os pedidos do lance: pronto (com o id do clipe) ou falhou (com o motivo).
// Devolve os pedidos fechados agora, para a bot avisar cada um.
func (b *Board) Finish(key, clip, fail string, now time.Time) ([]Render, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.rendersLocked()
	var done []Render
	for i := range list {
		r := &list[i]
		if r.Key != key || r.State != RenderWait {
			continue
		}
		r.Done = now.UTC()
		if fail != "" {
			r.State, r.Err = RenderFailed, fail
		} else {
			r.State, r.Clip = RenderDone, clip
		}
		done = append(done, *r)
	}
	if len(done) == 0 {
		return nil, nil
	}
	return done, b.saveRenders(list, now)
}

// RenderAvg é quanto um lance pedido leva em média, pelo que o gravador mediu.
func (s Status) RenderAvg() time.Duration {
	if s.RenderSecs <= 0 {
		return 5 * time.Minute
	}
	return time.Duration(s.RenderSecs * float64(time.Second))
}

// RenderWait é a posição do lance na fila (0: está gravando; 1: é o próximo), a etapa se já
// está gravando e quanto falta mais ou menos.
func (s Status) RenderWait(pending []Render, key string) (pos int, job *Progress, eta time.Duration) {
	avg := s.RenderAvg()
	if s.Job != nil && s.Job.Key == key {
		return 0, s.Job, time.Duration(float64(avg) * max(1-s.Job.Pct/100, 0.05))
	}
	var busy time.Duration // o que falta do que está gravando agora
	if s.Job != nil {
		whole := avg
		if s.Job.Key == "" {
			whole = s.Avg() // uma partida automática
		}
		busy = time.Duration(float64(whole) * max(1-s.Job.Pct/100, 0.05))
		pos = 1
	}
	ahead := 0
	for _, r := range pending {
		if r.Key == key {
			break
		}
		if s.Job == nil || r.Key != s.Job.Key {
			ahead++
		}
	}
	if s.Job == nil {
		pos = 1
	}
	return pos + ahead, nil, busy + time.Duration(ahead+1)*avg
}

// CleanStage é a etapa em português de gente, para a barra.
func CleanStage(stage string) string {
	switch strings.ToLower(stage) {
	case "baixando":
		return "baixando a demo"
	case "lendo":
		return "lendo a demo"
	case "abrindo":
		return "abrindo no CS2"
	case "gravando":
		return "gravando"
	case "enviando":
		return "mandando pro site"
	}
	return stage
}
