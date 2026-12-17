package friends

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Joined guarda quem entrou na matilha pelo /matilha da bot, em DATA_DIR/matilha.json.
// A lista do repositório (data/friends.json) continua mandando: quem já está nela não entra
// de novo por aqui, e se alguém da lista também estiver no arquivo, vale a lista.
// Duas instâncias podem dividir o arquivo na troca de versão, então Add e Remove relêem o
// arquivo antes de alterar, e nunca gravam por cima de um arquivo ilegível.
type Joined struct {
	path string

	mu   sync.Mutex
	list []Member
	// info é o arquivo da última leitura. Cada gravação troca o arquivo por rename, então um
	// inode novo diz que mudou mesmo quando o relógio do disco não andou entre duas gravações.
	info os.FileInfo
	bad  bool
}

// Member é quem entrou pela bot: o Friend de sempre, mais quem pediu e quando.
type Member struct {
	Friend
	// By é o id do Telegram de quem pediu a entrada.
	By int64     `json:"by"`
	At time.Time `json:"at"`
}

// JoinedMax é quantas pessoas podem entrar pela bot. Cada uma custa chamadas ao Leetify a cada ciclo.
const JoinedMax = 40

// NameMax é o tamanho máximo do nick, em letras.
const NameMax = 32

var (
	ErrJoinedUnreadable = errors.New("matilha.json ilegível: conserte ou apague o arquivo (a cópia ficou em matilha.json.bak)")
	ErrAlready          = errors.New("essa conta da Steam já está na matilha")
	ErrNameTaken        = errors.New("esse nick já é de outra pessoa da matilha")
	ErrOnePerAccount    = errors.New("essa conta do Telegram já colocou alguém na matilha")
	ErrFull             = errors.New("a lista de quem entrou pela bot está cheia")
	ErrBadSteam         = errors.New("steam64 inválido")
	ErrBadName          = errors.New("nick vazio")
)

// OpenJoined lê o arquivo se existir. Arquivo ilegível devolve erro e uma lista vazia, só de leitura.
func OpenJoined(path string) (*Joined, error) {
	j := &Joined{path: path}
	_, err := j.Reload()
	return j, err
}

// Reload relê o arquivo se ele mudou desde a última leitura. Devolve se a lista mudou.
func (j *Joined) Reload() (bool, error) {
	if j == nil {
		return false, nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.loadLocked(false)
}

func (j *Joined) loadLocked(force bool) (bool, error) {
	st, err := os.Stat(j.path)
	if errors.Is(err, os.ErrNotExist) {
		changed := len(j.list) > 0
		j.list, j.info, j.bad = nil, nil, false
		return changed, nil
	}
	if err != nil {
		return false, err
	}
	if !force && !j.bad && sameFile(j.info, st) {
		return false, nil
	}
	raw, err := os.ReadFile(j.path)
	if err == nil {
		var list []Member
		if err = json.Unmarshal(raw, &list); err == nil {
			list = cleanMembers(list)
			changed := len(list) != len(j.list)
			for i := range list {
				if !changed && (list[i].Steam64ID != j.list[i].Steam64ID || list[i].Nome != j.list[i].Nome || list[i].Telegram != j.list[i].Telegram) {
					changed = true
				}
			}
			j.list, j.info, j.bad = list, st, false
			return changed, nil
		}
		_ = os.WriteFile(j.path+".bak", raw, 0o600)
	}
	j.bad = true
	return false, fmt.Errorf("lendo %s: %w", j.path, err)
}

// cleanMembers descarta entradas que a mão de alguém estragou: sem nome, steam64 inválido ou repetido.
func cleanMembers(in []Member) []Member {
	seen := map[string]bool{}
	out := make([]Member, 0, len(in))
	for _, m := range in {
		m.Nome = CleanName(m.Nome)
		if m.Nome == "" || !steam64.MatchString(m.Steam64ID) || seen[m.Steam64ID] {
			continue
		}
		m.Telegram = strings.TrimPrefix(strings.TrimSpace(m.Telegram), "@")
		if m.Telegram != "" && !tgUser.MatchString(m.Telegram) && !tgID.MatchString(m.Telegram) {
			m.Telegram = ""
		}
		m.ForaDoRanking, m.Partidas, m.LeetifyURL, m.SteamURL = false, 0, "", ""
		seen[m.Steam64ID] = true
		out = append(out, m)
	}
	return out
}

// CleanName tira controle e espaço sobrando, e corta o nick em NameMax letras.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > NameMax {
		s = strings.TrimSpace(string(r[:NameMax]))
	}
	return s
}

// ValidSteam64 diz se o texto tem o formato de um steam64 de conta individual.
func ValidSteam64(s string) bool { return steam64.MatchString(s) }

// List devolve uma cópia de quem entrou pela bot.
func (j *Joined) List() []Member {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]Member(nil), j.list...)
}

// Merge junta a lista do repositório com quem entrou pela bot, sem repetir steam64.
// Quem está na lista do repositório fica como está lá.
func (j *Joined) Merge(base []Friend) []Friend {
	extra := j.List()
	if len(extra) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base))
	for _, f := range base {
		seen[f.Steam64ID] = true
	}
	out := append(make([]Friend, 0, len(base)+len(extra)), base...)
	for _, m := range extra {
		if seen[m.Steam64ID] {
			continue
		}
		seen[m.Steam64ID] = true
		out = append(out, m.Friend)
	}
	return out
}

// Add põe alguém na matilha. base é a lista do repositório, para não repetir steam64 nem nick.
// Admin (admin=true) pode pôr mais de uma pessoa com a mesma conta do Telegram.
func (j *Joined) Add(m Member, base []Friend, admin bool) error {
	m.Nome = CleanName(m.Nome)
	if m.Nome == "" {
		return ErrBadName
	}
	if !steam64.MatchString(m.Steam64ID) {
		return ErrBadSteam
	}
	m.ForaDoRanking, m.Partidas, m.LeetifyURL, m.SteamURL = false, 0, "", ""
	m.At = m.At.UTC()
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, err := j.loadLocked(true); err != nil {
		return ErrJoinedUnreadable
	}
	all := append([]Friend(nil), base...)
	for _, x := range j.list {
		all = append(all, x.Friend)
	}
	for _, f := range all {
		if f.Steam64ID == m.Steam64ID {
			return ErrAlready
		}
	}
	for _, f := range all {
		if strings.EqualFold(CleanName(f.Nome), m.Nome) {
			return ErrNameTaken
		}
	}
	if !admin {
		for _, x := range j.list {
			if x.By == m.By {
				return ErrOnePerAccount
			}
		}
	}
	if len(j.list) >= JoinedMax {
		return ErrFull
	}
	prev := j.list
	j.list = append(append([]Member(nil), j.list...), m)
	if err := j.saveLocked(); err != nil {
		j.list = prev
		return err
	}
	return nil
}

// Remove tira quem entrou pela bot. Devolve quem saiu, ou false se o steam64 não estava no arquivo.
func (j *Joined) Remove(steam string) (Member, bool, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if _, err := j.loadLocked(true); err != nil {
		return Member{}, false, ErrJoinedUnreadable
	}
	for i, x := range j.list {
		if x.Steam64ID != steam {
			continue
		}
		prev := j.list
		j.list = append(append([]Member(nil), j.list[:i]...), j.list[i+1:]...)
		if err := j.saveLocked(); err != nil {
			j.list = prev
			return Member{}, false, err
		}
		return x, true, nil
	}
	return Member{}, false, nil
}

// saveLocked grava num temporário, força para o disco e só então troca o arquivo.
func (j *Joined) saveLocked() error {
	raw, err := json.MarshalIndent(j.list, "", "  ")
	if err != nil {
		return err
	}
	tmp := j.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, j.path); err != nil {
		return err
	}
	if st, err := os.Stat(j.path); err == nil {
		j.info = st
	}
	return nil
}

func sameFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}

var vanityURL = regexp.MustCompile(`(?i)^(?:https?://)?(?:www\.)?steamcommunity\.com/id/([A-Za-z0-9_-]{2,32})/?(?:[?#].*)?$`)

// SteamRef lê o que a pessoa mandou para dizer quem ela é na Steam: o steam64, o link do perfil
// (profiles/7656119...), o link do Leetify ou o link de apelido (id/apelido). Com apelido, o
// steam64 vem vazio e vanity diz qual apelido a Steam precisa resolver.
func SteamRef(s string) (id, vanity string, ok bool) {
	s = strings.Trim(strings.TrimSpace(s), "<>")
	if steam64.MatchString(s) {
		return s, "", true
	}
	if m := fromURL.FindStringSubmatch(s); m != nil {
		return m[1], "", true
	}
	if m := vanityURL.FindStringSubmatch(s); m != nil {
		return "", m[1], true
	}
	return "", "", false
}
