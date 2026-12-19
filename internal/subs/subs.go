// Package subs guarda os clipes que a matilha manda à mão, pela Perfeitinha ou
// pelo formulário do site, fora do Allstar.
//
// Tudo fica em DATA_DIR: a lista em subs.json e os vídeos em subs/. Durante a
// troca de versão as duas instâncias podem escrever, então toda escrita relê o
// arquivo com uma trava (flock) antes de mexer.
package subs

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// MaxVideo é o limite de um vídeo mandado pelo site. Pela bot o Telegram corta em 20 MB.
	MaxVideo = 90 << 20
	// MaxClips é quantos clipes manuais ficam guardados; os mais velhos saem primeiro.
	MaxClips = 300
	// PerDay é quantos clipes uma pessoa pode mandar em 24 horas.
	PerDay = 15
	// MaxTitle é o tamanho máximo do título, em caracteres.
	MaxTitle = 120
	// MaxAuto é quantos clipes gravados pelo gravador da BNF ficam guardados, à parte dos
	// manuais: um não empurra o outro para fora. 240 clipes de uns 6 MB dão perto de 1,5 GB.
	MaxAuto = 240
	// SourceBNF marca o clipe que o gravador da BNF fez a partir da demo.
	SourceBNF = "bnf"
)

var (
	ErrNotFound  = errors.New("clipe não encontrado")
	ErrTooBig    = errors.New("o vídeo passa do limite")
	ErrNotVideo  = errors.New("o arquivo não parece um vídeo MP4, MOV ou WebM")
	ErrBadLink   = errors.New("link não aceito")
	ErrTooMany   = errors.New("muitos clipes em pouco tempo")
	ErrNoContent = errors.New("falta o vídeo ou o link")
	// ErrDuplicate é o clipe do gravador que já está guardado (mesma Key).
	ErrDuplicate = errors.New("esse lance já foi gravado")
)

// Clip é um clipe mandado à mão. Tem vídeo guardado aqui (File) ou um link para fora (Link).
type Clip struct {
	ID      string `json:"id"`
	SteamID string `json:"steam64_id,omitempty"`
	Title   string `json:"title"`
	Link    string `json:"link,omitempty"`
	File    string `json:"file,omitempty"`
	Mime    string `json:"mime,omitempty"`
	// TGFile é o file_id do Telegram, para a bot reenviar sem baixar de novo.
	TGFile string `json:"tg_file,omitempty"`
	// TGThumb diz que o TGFile subiu já com a capa como miniatura (ou quando a capa não deu para
	// fazer). O clipe do gravador que subiu antes disso aparece preto no Telegram: sobe de novo,
	// uma vez, com a capa.
	TGThumb bool `json:"tg_thumb,omitempty"`
	// MixID liga o clipe ao mix em que a jogada aconteceu.
	MixID     string    `json:"mix,omitempty"`
	By        int64     `json:"by,omitempty"`
	ByName    string    `json:"by_name,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// Source vazio é clipe mandado à mão; SourceBNF é do gravador da BNF.
	Source string `json:"source,omitempty"`
	// Key é a identidade do lance no gravador (partida, jogador e rounds), para o mesmo
	// lance não entrar duas vezes quando o gravador repete um envio.
	Key string `json:"key,omitempty"`
	// Map e PlayedAt vêm da demo, no clipe do gravador.
	Map      string    `json:"map,omitempty"`
	PlayedAt time.Time `json:"played_at,omitzero"`
	// Feature marca o clipe do gravador que é a jogada da partida ("jogada") ou o melhor
	// lance do MVP da matilha ("mvp"), e Stats é a linha de números do MVP.
	Feature []string `json:"feature,omitempty"`
	Stats   string   `json:"stats,omitempty"`
}

// Auto diz se o clipe foi gravado pelo gravador da BNF.
func (c Clip) Auto() bool { return c.Source == SourceBNF }

// Video diz se o clipe tem o vídeo guardado no site.
func (c Clip) Video() bool { return c.File != "" }

// Path é o caminho público do vídeo no site.
func (c Clip) Path() string {
	if c.File == "" {
		return ""
	}
	return "/m/" + c.File
}

// Host é o nome curto do site do link: YouTube, Medal, Twitch...
func (c Clip) Host() string {
	if c.Link == "" {
		return ""
	}
	u, err := url.Parse(c.Link)
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	h = strings.TrimPrefix(h, "m.")
	for _, s := range linkHosts {
		if h == s.host || strings.HasSuffix(h, "."+s.host) {
			return s.name
		}
	}
	return h
}

// YouTubeID devolve o id do vídeo quando o link é do YouTube, para mostrar a capa.
func (c Clip) YouTubeID() string {
	u, err := url.Parse(c.Link)
	if err != nil {
		return ""
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	h = strings.TrimPrefix(h, "m.")
	var id string
	switch h {
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	case "youtube.com":
		if v := u.Query().Get("v"); v != "" {
			id = v
		} else if rest, ok := strings.CutPrefix(u.Path, "/shorts/"); ok {
			id = strings.Trim(rest, "/")
		}
	}
	if !ytID.MatchString(id) {
		return ""
	}
	return id
}

var ytID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

var linkHosts = []struct{ host, name string }{
	{"allstar.gg", "Allstar"},
	{"youtube.com", "YouTube"},
	{"youtu.be", "YouTube"},
	{"medal.tv", "Medal"},
	{"twitch.tv", "Twitch"},
	{"kick.com", "Kick"},
	{"streamable.com", "Streamable"},
	{"outplayed.tv", "Outplayed"},
	{"x.com", "X"},
	{"twitter.com", "X"},
	{"tiktok.com", "TikTok"},
	{"instagram.com", "Instagram"},
	{"gfycat.com", "Gfycat"},
	{"imgur.com", "Imgur"},
}

// CleanLink aceita só https de sites de vídeo conhecidos e tira o que não serve do link.
func CleanLink(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 500 {
		return "", ErrBadLink
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Port() != "" {
		return "", ErrBadLink
	}
	if u.Scheme == "http" {
		u.Scheme = "https"
	}
	if u.Scheme != "https" {
		return "", ErrBadLink
	}
	h := strings.ToLower(u.Hostname())
	ok := false
	for _, s := range linkHosts {
		if h == s.host || strings.HasSuffix(h, "."+s.host) {
			ok = true
			break
		}
	}
	if !ok {
		return "", ErrBadLink
	}
	u.Fragment = ""
	return u.String(), nil
}

// LinkHosts lista os nomes dos sites aceitos, para a ajuda.
func LinkHosts() string {
	var names []string
	for _, s := range linkHosts {
		if !slices.Contains(names, s.name) {
			names = append(names, s.name)
		}
	}
	return strings.Join(names, ", ")
}

var linkInText = regexp.MustCompile(`(?i)\b(?:https?://)?(?:[a-z0-9-]+\.)*(?:` + hostPattern() + `)(?:/[^\s<>"]*)?`)

func hostPattern() string {
	var parts []string
	for _, s := range linkHosts {
		parts = append(parts, regexp.QuoteMeta(s.host))
	}
	return strings.Join(parts, "|")
}

// FindLink acha o primeiro link aceito no meio de um texto e devolve o resto como título.
func FindLink(text string) (link, rest string, ok bool) {
	loc := linkInText.FindStringIndex(text)
	if loc == nil {
		return "", text, false
	}
	l, err := CleanLink(text[loc[0]:loc[1]])
	if err != nil {
		return "", text, false
	}
	rest = strings.TrimSpace(text[:loc[0]] + " " + text[loc[1]:])
	return l, strings.Join(strings.Fields(rest), " "), true
}

// CleanTitle tira quebra de linha e corta no tamanho máximo.
func CleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > MaxTitle {
		s = string([]rune(s)[:MaxTitle-1]) + "…"
	}
	return s
}

// Sniff olha os primeiros bytes e diz o tipo do vídeo.
func Sniff(head []byte) (mime, ext string, ok bool) {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		if string(head[8:12]) == "qt  " {
			return "video/quicktime", ".mov", true
		}
		return "video/mp4", ".mp4", true
	}
	if len(head) >= 4 && bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return "video/webm", ".webm", true
	}
	return "", "", false
}

type Store struct {
	dir   string
	key   []byte
	mu    sync.Mutex
	clips []Clip
	// seen é o arquivo lido por último. A troca por rename muda o inode, então
	// os.SameFile percebe escrita da outra instância mesmo no mesmo milissegundo.
	seen os.FileInfo
}

// Open abre (ou cria) o armazenamento em dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "subs"), 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir}
	key, err := loadKey(filepath.Join(dir, "subs.key"))
	if err != nil {
		return nil, err
	}
	s.key = key
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

func loadKey(path string) ([]byte, error) {
	if raw, err := os.ReadFile(path); err == nil && len(raw) >= 32 {
		return raw, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		// A outra instância criou agora; usa a dela.
		time.Sleep(50 * time.Millisecond)
		raw, rerr := os.ReadFile(path)
		if rerr != nil || len(raw) < 32 {
			return nil, fmt.Errorf("subs.key ilegível")
		}
		return raw, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Write(key); err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Store) listPath() string { return filepath.Join(s.dir, "subs.json") }

// reload relê o arquivo se ele mudou. Precisa de s.mu travado.
func (s *Store) reload() error {
	st, err := os.Stat(s.listPath())
	if errors.Is(err, os.ErrNotExist) {
		s.clips, s.seen = nil, nil
		return nil
	}
	if err != nil {
		return err
	}
	if s.seen != nil && os.SameFile(s.seen, st) && st.ModTime().Equal(s.seen.ModTime()) && st.Size() == s.seen.Size() {
		return nil
	}
	raw, err := os.ReadFile(s.listPath())
	if err != nil {
		return err
	}
	var list []Clip
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &list); err != nil {
			return fmt.Errorf("subs.json ilegível: %w", err)
		}
	}
	if list == nil {
		list = []Clip{}
	}
	s.clips, s.seen = list, st
	return nil
}

// List devolve os clipes, do mais novo para o mais velho.
func (s *Store) List() []Clip {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reload()
	out := slices.Clone(s.clips)
	slices.SortStableFunc(out, func(a, b Clip) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// Get acha um clipe pelo id.
func (s *Store) Get(id string) (Clip, bool) {
	for _, c := range s.List() {
		if c.ID == id {
			return c, true
		}
	}
	return Clip{}, false
}

// modify trava o arquivo, relê, aplica fn e grava. Se fn falhar, nada muda.
func (s *Store) modify(fn func(list []Clip) ([]Clip, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	lf, err := os.OpenFile(filepath.Join(s.dir, "subs.lock"), os.O_CREATE|os.O_RDWR, 0o600)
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
	list, err := fn(slices.Clone(s.clips))
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list, "", " ")
	if err != nil {
		return err
	}
	tmp := s.listPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.listPath()); err != nil {
		return err
	}
	s.clips = list
	if st, err := os.Stat(s.listPath()); err == nil {
		s.seen = st
	}
	return nil
}

func newID() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Add guarda um clipe novo. Com video, grava o arquivo (até limit bytes) e confere se é vídeo mesmo.
func (s *Store) Add(c Clip, video io.Reader, limit int64, now time.Time) (Clip, error) {
	c.Title = CleanTitle(c.Title)
	c.ByName = CleanTitle(c.ByName)
	if c.Link != "" {
		l, err := CleanLink(c.Link)
		if err != nil {
			return Clip{}, err
		}
		c.Link = l
	}
	if video == nil && c.Link == "" {
		return Clip{}, ErrNoContent
	}
	if c.Source != "" && c.Source != SourceBNF {
		c.Source = ""
	}
	if len(c.Key) > 200 {
		c.Key = c.Key[:200]
	}
	if c.Key != "" {
		if old, ok := s.ByKey(c.Key); ok {
			return old, ErrDuplicate
		}
	}
	if c.By != 0 && s.recentBy(c.By, now) >= PerDay {
		return Clip{}, ErrTooMany
	}
	c.ID = newID()
	c.CreatedAt = now.UTC()
	var written string
	if video != nil {
		name, mime, err := s.writeVideo(c.ID, video, limit)
		if err != nil {
			return Clip{}, err
		}
		c.File, c.Mime, written = name, mime, name
	}
	var dropped []Clip
	err := s.modify(func(list []Clip) ([]Clip, error) {
		if c.Key != "" {
			for _, x := range list {
				if x.Key == c.Key {
					return nil, ErrDuplicate
				}
			}
		}
		list = append(list, c)
		slices.SortStableFunc(list, func(a, b Clip) int { return a.CreatedAt.Compare(b.CreatedAt) })
		// Manuais e gravados têm limites separados; os mais velhos de cada grupo saem primeiro.
		capOf := func(x Clip) int {
			if x.Auto() {
				return MaxAuto
			}
			return MaxClips
		}
		count := map[bool]int{}
		for _, x := range list {
			count[x.Auto()]++
		}
		kept := list[:0:0]
		for _, x := range list {
			if count[x.Auto()] > capOf(x) {
				count[x.Auto()]--
				dropped = append(dropped, x)
				continue
			}
			kept = append(kept, x)
		}
		return kept, nil
	})
	if err != nil {
		if written != "" {
			os.Remove(filepath.Join(s.dir, "subs", written))
		}
		return Clip{}, err
	}
	for _, d := range dropped {
		if d.File != "" {
			os.Remove(filepath.Join(s.dir, "subs", d.File))
			s.removePoster(d.ID)
		}
	}
	return c, nil
}

// ByKey acha o clipe do gravador pela Key do lance.
func (s *Store) ByKey(key string) (Clip, bool) {
	if key == "" {
		return Clip{}, false
	}
	for _, c := range s.List() {
		if c.Key == key {
			return c, true
		}
	}
	return Clip{}, false
}

func (s *Store) recentBy(user int64, now time.Time) int {
	n := 0
	for _, c := range s.List() {
		if c.By == user && now.Sub(c.CreatedAt) < 24*time.Hour {
			n++
		}
	}
	return n
}

func (s *Store) writeVideo(id string, r io.Reader, limit int64) (name, mime string, err error) {
	if limit <= 0 || limit > MaxVideo {
		limit = MaxVideo
	}
	head := make([]byte, 16)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		if errors.Is(err, io.EOF) {
			return "", "", ErrNotVideo
		}
		return "", "", err
	}
	head = head[:n]
	mime, ext, ok := Sniff(head)
	if !ok {
		return "", "", ErrNotVideo
	}
	name = id + ext
	path := filepath.Join(s.dir, "subs", name)
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", err
	}
	total, err := io.Copy(f, io.MultiReader(bytes.NewReader(head), io.LimitReader(r, limit-int64(len(head))+1)))
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && total > limit {
		err = ErrTooBig
	}
	if err != nil {
		os.Remove(path + ".tmp")
		return "", "", err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		os.Remove(path + ".tmp")
		return "", "", err
	}
	return name, mime, nil
}

// Update muda um clipe guardado.
func (s *Store) Update(id string, fn func(c *Clip)) (Clip, error) {
	var out Clip
	err := s.modify(func(list []Clip) ([]Clip, error) {
		for i := range list {
			if list[i].ID == id {
				fn(&list[i])
				list[i].Title = CleanTitle(list[i].Title)
				out = list[i]
				return list, nil
			}
		}
		return nil, ErrNotFound
	})
	return out, err
}

// Delete apaga o clipe e o vídeo.
func (s *Store) Delete(id string) error {
	var gone Clip
	err := s.modify(func(list []Clip) ([]Clip, error) {
		for i := range list {
			if list[i].ID == id {
				gone = list[i]
				return slices.Delete(list, i, i+1), nil
			}
		}
		return nil, ErrNotFound
	})
	if err == nil && gone.File != "" {
		os.Remove(filepath.Join(s.dir, "subs", gone.File))
		s.removePoster(gone.ID)
	}
	return err
}

var fileName = regexp.MustCompile(`^[0-9a-f]{10}\.(mp4|mov|webm)$`)

// Open abre o vídeo pelo nome público. Só aceita nomes que a própria loja gerou.
func (s *Store) OpenVideo(name string) (*os.File, Clip, error) {
	if !fileName.MatchString(name) {
		return nil, Clip{}, ErrNotFound
	}
	for _, c := range s.List() {
		if c.File == name {
			f, err := os.Open(filepath.Join(s.dir, "subs", name))
			return f, c, err
		}
	}
	return nil, Clip{}, ErrNotFound
}

// Pass é quem pode mandar clipe pelo site: o usuário do Telegram e o nome dele.
type Pass struct {
	User int64
	Name string
	Exp  time.Time
}

// Sign gera o link de acesso ao formulário. Quem tem o link manda clipe em nome da pessoa até expirar.
func (s *Store) Sign(user int64, name string, exp time.Time) string {
	return s.SignFor("subs", user, name, exp)
}

// SignFor é o Sign de outro formulário do site (form = "overwatch", por exemplo): o link de um
// formulário não abre o outro.
func (s *Store) SignFor(form string, user int64, name string, exp time.Time) string {
	payload := strconv.FormatInt(user, 36) + "." + strconv.FormatInt(exp.Unix(), 36) + "." + base64.RawURLEncoding.EncodeToString([]byte(CleanTitle(name)))
	return payload + "." + s.mac(form, payload)
}

func (s *Store) mac(form, payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(form + "-pass:" + payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:18])
}

// Verify confere o link de acesso.
func (s *Store) Verify(tok string, now time.Time) (Pass, bool) {
	return s.VerifyFor("subs", tok, now)
}

// VerifyFor confere o link de acesso de um formulário assinado com SignFor.
func (s *Store) VerifyFor(form, tok string, now time.Time) (Pass, bool) {
	if len(tok) > 300 {
		return Pass{}, false
	}
	i := strings.LastIndexByte(tok, '.')
	if i < 0 {
		return Pass{}, false
	}
	payload, sig := tok[:i], tok[i+1:]
	if !hmac.Equal([]byte(sig), []byte(s.mac(form, payload))) {
		return Pass{}, false
	}
	parts := strings.Split(payload, ".")
	if len(parts) != 3 {
		return Pass{}, false
	}
	user, err1 := strconv.ParseInt(parts[0], 36, 64)
	exp, err2 := strconv.ParseInt(parts[1], 36, 64)
	name, err3 := base64.RawURLEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return Pass{}, false
	}
	p := Pass{User: user, Name: string(name), Exp: time.Unix(exp, 0)}
	if !now.Before(p.Exp) {
		return p, false
	}
	return p, true
}
