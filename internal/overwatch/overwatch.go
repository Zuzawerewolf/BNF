// Package overwatch guarda os casos de revisão de demo da matilha. Alguém da matilha sobe a demo
// de uma partida pelo site, o grupo vota no Telegram e, passado o prazo, o caso fecha com o
// veredito da maioria. A demo é apagada no fechamento: fica só o resultado.
//
// A lista fica em DATA_DIR/overwatch.json e as demos em DATA_DIR/overwatch/. Durante a troca de
// versão as duas instâncias podem escrever, então toda escrita trava o arquivo (flock) e relê
// antes de mexer. Um overwatch.json ilegível nunca é sobrescrito: a escrita é recusada e o
// conteúdo vai para overwatch.json.bak.
package overwatch

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// Window é o prazo de votação. Depois dele o caso fecha e a demo é apagada.
	Window = 7 * 24 * time.Hour
	// DefaultMax é o tamanho máximo de uma demo quando OVERWATCH_MAX_MB não diz outro. Fica abaixo
	// dos 100 MB que a Cloudflare deixa passar num envio.
	DefaultMax = 95 << 20
	// PerUser é quantos casos abertos uma pessoa pode ter ao mesmo tempo.
	PerUser = 2
	// MaxOpen é quantos casos podem estar abertos ao mesmo tempo, para o disco não encher.
	MaxOpen = 10
	// MaxKept é quantos casos ficam guardados; os encerrados mais velhos saem primeiro.
	MaxKept = 200
	// DemoPass é o formulário do link assinado que baixa uma demo (subs.SignFor), e DemoTTL quanto
	// ele vale. A demo tem SteamID, nome e chat dos dez jogadores: só baixa quem é da matilha,
	// pelo link pessoal que a bot manda no privado.
	DemoPass = "owdemo"
	DemoTTL  = 2 * time.Hour
	// orphanAge é a idade a partir da qual um arquivo em overwatch/ sem caso é lixo de envio
	// interrompido. Precisa passar do tempo máximo de um envio.
	orphanAge = 2 * time.Hour
)

// Vereditos. O valor é o que fica no arquivo; Label dá o nome na tela.
const (
	Cheater = "cheater"
	Doubt   = "duvida"
	Clean   = "limpo"
)

// Verdicts é a ordem dos botões e das barras.
var Verdicts = []string{Cheater, Doubt, Clean}

// Label é o nome do veredito. Vazio é caso fechado sem maioria (empate ou ninguém votou).
func Label(v string) string {
	switch v {
	case Cheater:
		return "Cheater"
	case Doubt:
		return "Na dúvida"
	case Clean:
		return "Limpo"
	}
	return "Sem veredito"
}

var (
	ErrNotFound   = errors.New("caso não encontrado")
	ErrClosed     = errors.New("a votação desse caso já fechou")
	ErrTooBig     = errors.New("a demo passa do limite")
	ErrNotDemo    = errors.New("o arquivo não parece uma demo")
	ErrNoDemo     = errors.New("falta a demo")
	ErrNoSuspect  = errors.New("falta dizer quem é o suspeito")
	ErrTooMany    = errors.New("muitos casos abertos da mesma pessoa")
	ErrFull       = errors.New("muitos casos abertos")
	ErrOwnCase    = errors.New("quem abriu o caso não vota")
	ErrBadVote    = errors.New("voto inválido")
	ErrUnreadable = errors.New("overwatch.json ilegível: conserte ou apague o arquivo (a cópia ficou em overwatch.json.bak-<data>)")
)

// Case é uma demo mandada para a matilha julgar.
type Case struct {
	ID string `json:"id"`
	// By é o id do Telegram de quem abriu (só interno); ByName, o nome dessa pessoa na matilha.
	By     int64  `json:"by"`
	ByName string `json:"by_name"`
	// Suspect é quem a matilha deve olhar: nick, Steam, ou time e posição no placar.
	Suspect string `json:"suspect"`
	// Match é o id da partida no site, o código de compartilhamento ou outro identificador.
	Match  string `json:"match,omitempty"`
	Map    string `json:"map,omitempty"`
	Rounds string `json:"rounds,omitempty"`
	Note   string `json:"note,omitempty"`
	// File é o nome da demo em overwatch/. Fica vazio quando a demo é apagada.
	File      string    `json:"file,omitempty"`
	Size      int64     `json:"size,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Deadline  time.Time `json:"deadline"`
	// Votes é o voto de cada um, pelo id do Telegram. Trocar o voto sobrescreve.
	Votes    map[int64]string `json:"votes,omitempty"`
	ClosedAt time.Time        `json:"closed_at,omitzero"`
	Result   string           `json:"result,omitempty"`
	// Msgs é o cartão do caso em cada grupo (chat → mensagem); grupo sem cartão ganha o seu na
	// próxima volta da bot. Announced diz que o veredito já foi anunciado.
	Msgs      map[int64]int64 `json:"msgs,omitempty"`
	Announced bool            `json:"announced,omitempty"`
}

// Open diz se o caso ainda não foi fechado. Passado o prazo ele fecha na próxima varredura.
func (c Case) Open() bool { return c.ClosedAt.IsZero() }

// Voting diz se ainda dá para votar e baixar a demo.
func (c Case) Voting(now time.Time) bool { return c.Open() && now.Before(c.Deadline) }

// Ext é a extensão da demo guardada (.dem, .dem.zst...).
func (c Case) Ext() string {
	if i := strings.IndexByte(c.File, '.'); i >= 0 {
		return c.File[i:]
	}
	return ""
}

// Tally é a contagem de votos.
type Tally struct{ Cheater, Doubt, Clean int }

func (t Tally) Total() int { return t.Cheater + t.Doubt + t.Clean }

// Of é a contagem de um veredito.
func (t Tally) Of(v string) int {
	switch v {
	case Cheater:
		return t.Cheater
	case Doubt:
		return t.Doubt
	case Clean:
		return t.Clean
	}
	return 0
}

// Verdict é o veredito da maioria simples. Sem votos ou com empate no topo, não há veredito.
func (t Tally) Verdict() string {
	best, n, tie := "", 0, false
	for _, v := range Verdicts {
		switch c := t.Of(v); {
		case c > n:
			best, n, tie = v, c, false
		case c == n && c > 0:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}

func (c Case) Tally() Tally {
	var t Tally
	for _, v := range c.Votes {
		switch v {
		case Cheater:
			t.Cheater++
		case Doubt:
			t.Doubt++
		case Clean:
			t.Clean++
		}
	}
	return t
}

func (c Case) clone() Case {
	if c.Votes != nil {
		v := make(map[int64]string, len(c.Votes))
		for k, x := range c.Votes {
			v[k] = x
		}
		c.Votes = v
	}
	if c.Msgs != nil {
		m := make(map[int64]int64, len(c.Msgs))
		for k, x := range c.Msgs {
			m[k] = x
		}
		c.Msgs = m
	}
	return c
}

// tidy junta os espaços e corta no tamanho.
func tidy(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n-1]) + "…"
	}
	return s
}

var leetifyMatch = regexp.MustCompile(`leetify\.com/app/match-details/([A-Za-z0-9-]{3,80})`)

// CleanMatch aceita o id da partida, o código de compartilhamento ou o link da partida no Leetify
// (do qual tira o id).
func CleanMatch(s string) string {
	if m := leetifyMatch.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return tidy(s, 100)
}

// Sniff olha os primeiros bytes e devolve a extensão da demo. Demo do CS2 (ou do CS:GO) direto,
// ou compactada em bzip2, zstd ou gzip, que é como a Valve e a FACEIT entregam. ZIP não entra:
// seria preciso abrir o arquivo para saber se dentro tem mesmo uma demo.
func Sniff(head []byte) (ext string, ok bool) {
	switch {
	case bytes.HasPrefix(head, []byte("PBDEMS2\x00")), bytes.HasPrefix(head, []byte("HL2DEMO\x00")):
		return ".dem", true
	case bytes.HasPrefix(head, []byte("BZh")):
		return ".dem.bz2", true
	case bytes.HasPrefix(head, []byte{0x28, 0xB5, 0x2F, 0xFD}):
		return ".dem.zst", true
	case bytes.HasPrefix(head, []byte{0x1F, 0x8B}):
		return ".dem.gz", true
	}
	return "", false
}

var fileName = regexp.MustCompile(`^[0-9a-f]{10}\.(dem|dem\.bz2|dem\.zst|dem\.gz)$`)

// Store guarda os casos. Max é o limite de uma demo, em bytes.
type Store struct {
	dir  string
	Max  int64
	mu   sync.Mutex
	list []Case
	seen os.FileInfo
	// bad é o conteúdo ilegível já copiado para um .bak, para não copiar o mesmo a cada leitura.
	bad [32]byte

	// pending são as vagas reservadas por envios ainda subindo, por pessoa e no total.
	rmu        sync.Mutex
	pending    map[int64]int
	pendingAll int
}

// Open abre o armazenamento em dir sem criar nada: na réplica o diretório é só leitura.
func Open(dir string, max int64) (*Store, error) {
	if max <= 0 {
		max = DefaultMax
	}
	s := &Store{dir: dir, Max: max}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) path() string         { return filepath.Join(s.dir, "overwatch.json") }
func (s *Store) demoDir() string      { return filepath.Join(s.dir, "overwatch") }
func (s *Store) demo(n string) string { return filepath.Join(s.demoDir(), n) }

// reload relê o arquivo se ele mudou. Precisa de s.mu travado.
func (s *Store) reload() error {
	st, err := os.Stat(s.path())
	if errors.Is(err, os.ErrNotExist) {
		s.list, s.seen = nil, nil
		return nil
	}
	if err != nil {
		return err
	}
	if s.seen != nil && os.SameFile(s.seen, st) && st.ModTime().Equal(s.seen.ModTime()) && st.Size() == s.seen.Size() {
		return nil
	}
	raw, err := os.ReadFile(s.path())
	if err != nil {
		return err
	}
	var list []Case
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &list); err != nil {
			// Guarda o que estava lá antes de qualquer coisa mexer no arquivo, uma cópia por estrago.
			if sum := sha256.Sum256(raw); sum != s.bad && !s.backedUp(sum) {
				bak := s.path() + ".bak-" + time.Now().UTC().Format("20060102T150405.000000000Z")
				if os.WriteFile(bak, raw, 0o600) == nil {
					s.bad = sum
				}
			}
			return fmt.Errorf("%w: %v", ErrUnreadable, err)
		}
	}
	s.list, s.seen = list, st
	return nil
}

// backedUp diz se esse conteúdo ilegível já tem cópia num .bak (de antes de um reinício, por exemplo).
func (s *Store) backedUp(sum [32]byte) bool {
	baks, _ := filepath.Glob(s.path() + ".bak-*")
	for _, b := range baks {
		if raw, err := os.ReadFile(b); err == nil && sha256.Sum256(raw) == sum {
			s.bad = sum
			return true
		}
	}
	return false
}

// List devolve os casos, do mais novo para o mais velho.
func (s *Store) List() []Case {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload()
	out := make([]Case, len(s.list))
	for i, c := range s.list {
		out[i] = c.clone()
	}
	slices.SortStableFunc(out, func(a, b Case) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// Get acha um caso pelo id.
func (s *Store) Get(id string) (Case, bool) {
	for _, c := range s.List() {
		if c.ID == id {
			return c, true
		}
	}
	return Case{}, false
}

// modify trava o arquivo, relê, aplica fn e grava. Se fn falhar, nada muda.
func (s *Store) modify(fn func(list []Case) ([]Case, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lf, err := os.OpenFile(filepath.Join(s.dir, "overwatch.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
	s.seen = nil
	if err := s.reload(); err != nil {
		return err
	}
	list := make([]Case, len(s.list))
	for i, c := range s.list {
		list[i] = c.clone()
	}
	list, err = fn(list)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	if err := writeSync(s.path(), raw); err != nil {
		return err
	}
	s.list = list
	if st, err := os.Stat(s.path()); err == nil {
		s.seen = st
	}
	return nil
}

// writeSync grava num temporário, força para o disco e só então troca, para uma queda no meio
// não deixar um JSON pela metade no lugar do arquivo bom.
func writeSync(path string, raw []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// limits confere os limites de casos abertos, contando também as vagas já reservadas.
func limits(list []Case, by int64, pendMine, pendAll int) error {
	open, mine := pendAll, pendMine
	for _, c := range list {
		if c.Open() {
			open++
			if c.By == by {
				mine++
			}
		}
	}
	if by != 0 && mine >= PerUser {
		return ErrTooMany
	}
	if open >= MaxOpen {
		return ErrFull
	}
	return nil
}

// reserve guarda uma vaga antes de a demo começar a subir: N envios em paralelo da mesma pessoa
// não gravam N demos para só depois descobrir que passaram do limite. A vaga sai quando o envio
// termina, dê certo (aí o caso já está na lista) ou não.
func (s *Store) reserve(by int64) (release func(), err error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if err := limits(s.List(), by, s.pending[by], s.pendingAll); err != nil {
		return nil, err
	}
	if s.pending == nil {
		s.pending = map[int64]int{}
	}
	s.pending[by]++
	s.pendingAll++
	return func() {
		s.rmu.Lock()
		defer s.rmu.Unlock()
		if s.pending[by]--; s.pending[by] <= 0 {
			delete(s.pending, by)
		}
		s.pendingAll--
	}, nil
}

// Add abre um caso com a demo lida de r (até s.Max bytes). A vaga é reservada antes de gravar a
// demo, para não encher o disco à toa, e os limites são conferidos de novo com a trava pegada.
func (s *Store) Add(c Case, r io.Reader, now time.Time) (Case, error) {
	c.Suspect = tidy(c.Suspect, 80)
	c.ByName = tidy(c.ByName, 60)
	c.Match = CleanMatch(c.Match)
	c.Map = tidy(c.Map, 40)
	c.Rounds = tidy(c.Rounds, 80)
	c.Note = tidy(c.Note, 400)
	if c.Suspect == "" {
		return Case{}, ErrNoSuspect
	}
	if r == nil {
		return Case{}, ErrNoDemo
	}
	release, err := s.reserve(c.By)
	if err != nil {
		return Case{}, err
	}
	defer release()
	c.ID = newID()
	c.CreatedAt = now.UTC()
	c.Deadline = c.CreatedAt.Add(Window)
	c.Votes, c.Msgs, c.Announced, c.ClosedAt, c.Result = nil, nil, false, time.Time{}, ""
	name, size, err := s.writeDemo(c.ID, r)
	if err != nil {
		return Case{}, err
	}
	c.File, c.Size = name, size
	var dropped []Case
	err = s.modify(func(list []Case) ([]Case, error) {
		if err := limits(list, c.By, 0, 0); err != nil {
			return nil, err
		}
		list = append(list, c)
		if extra := len(list) - MaxKept; extra > 0 {
			slices.SortStableFunc(list, func(a, b Case) int { return a.CreatedAt.Compare(b.CreatedAt) })
			kept := list[:0]
			for _, x := range list {
				if extra > 0 && !x.Open() {
					dropped = append(dropped, x)
					extra--
					continue
				}
				kept = append(kept, x)
			}
			list = kept
		}
		return list, nil
	})
	if err != nil {
		os.Remove(s.demo(name))
		return Case{}, err
	}
	for _, d := range dropped {
		if d.File != "" {
			os.Remove(s.demo(d.File))
		}
	}
	return c, nil
}

func (s *Store) writeDemo(id string, r io.Reader) (name string, size int64, err error) {
	head := make([]byte, 8)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		if errors.Is(err, io.EOF) {
			return "", 0, ErrNotDemo
		}
		return "", 0, err
	}
	head = head[:n]
	ext, ok := Sniff(head)
	if !ok {
		return "", 0, ErrNotDemo
	}
	if err := os.MkdirAll(s.demoDir(), 0o700); err != nil {
		return "", 0, err
	}
	name = id + ext
	path := s.demo(name)
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	size, err = io.Copy(f, io.MultiReader(bytes.NewReader(head), io.LimitReader(r, s.Max-int64(len(head))+1)))
	if err == nil && size > s.Max {
		err = ErrTooBig
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		os.Remove(path + ".tmp")
		return "", 0, err
	}
	return name, size, nil
}

// Update muda um caso guardado. Se fn falhar, nada muda.
func (s *Store) Update(id string, fn func(c *Case) error) (Case, error) {
	var out Case
	err := s.modify(func(list []Case) ([]Case, error) {
		i := slices.IndexFunc(list, func(c Case) bool { return c.ID == id })
		if i < 0 {
			return nil, ErrNotFound
		}
		if err := fn(&list[i]); err != nil {
			return nil, err
		}
		out = list[i].clone()
		return list, nil
	})
	return out, err
}

// Vote guarda o voto de user. Votar de novo no mesmo veredito não muda nada (changed = false),
// o que segura o clique duplicado; votar em outro troca o voto.
func (s *Store) Vote(id string, user int64, verdict string, now time.Time) (c Case, changed bool, err error) {
	if !slices.Contains(Verdicts, verdict) || user == 0 {
		return Case{}, false, ErrBadVote
	}
	err = s.modify(func(list []Case) ([]Case, error) {
		i := slices.IndexFunc(list, func(x Case) bool { return x.ID == id })
		if i < 0 {
			return nil, ErrNotFound
		}
		x := &list[i]
		switch {
		case !x.Voting(now):
			return nil, ErrClosed
		case x.By == user:
			return nil, ErrOwnCase
		case x.Votes[user] == verdict:
			// O mesmo voto de novo (clique duplicado) não grava nada.
			c = x.clone()
			return nil, errUnchanged
		}
		if x.Votes == nil {
			x.Votes = map[int64]string{}
		}
		x.Votes[user] = verdict
		c = x.clone()
		return list, nil
	})
	if errors.Is(err, errUnchanged) {
		return c, false, nil
	}
	return c, err == nil, err
}

var errUnchanged = errors.New("nada mudou")

// Sweep fecha os casos que passaram do prazo, com o veredito da maioria, e apaga as demos deles.
// Também apaga demos que ficaram sem caso (envio que caiu no meio). Devolve quantos fechou.
// Roda só na instância líder; se ela ficar fora, fecha tudo o que venceu quando voltar.
func (s *Store) Sweep(now time.Time) (int, error) {
	var gone []string
	closed := 0
	due := false
	for _, c := range s.List() {
		if c.Open() && !now.Before(c.Deadline) {
			due = true
			break
		}
	}
	if due {
		err := s.modify(func(list []Case) ([]Case, error) {
			for i := range list {
				c := &list[i]
				if !c.Open() || now.Before(c.Deadline) {
					continue
				}
				c.ClosedAt = now.UTC()
				c.Result = c.Tally().Verdict()
				if c.File != "" {
					gone = append(gone, c.File)
				}
				c.File = ""
				closed++
			}
			return list, nil
		})
		if err != nil {
			return 0, err
		}
	}
	for _, n := range gone {
		if err := os.Remove(s.demo(n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return closed, err
		}
	}
	s.removeOrphans(now)
	return closed, nil
}

func (s *Store) removeOrphans(now time.Time) {
	entries, err := os.ReadDir(s.demoDir())
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, c := range s.List() {
		if c.File != "" {
			keep[c.File] = true
		}
	}
	for _, e := range entries {
		if keep[e.Name()] || e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > orphanAge {
			os.Remove(s.demo(e.Name()))
		}
	}
}

// OpenDemo abre a demo de um caso ainda em votação.
func (s *Store) OpenDemo(id string, now time.Time) (*os.File, Case, error) {
	c, ok := s.Get(id)
	if !ok || !c.Voting(now) || !fileName.MatchString(c.File) {
		return nil, Case{}, ErrNotFound
	}
	f, err := os.Open(s.demo(c.File))
	if err != nil {
		return nil, Case{}, ErrNotFound
	}
	return f, c, nil
}
