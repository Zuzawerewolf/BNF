package bot

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// ato é o Telegram de alguém da matilha, visto no grupo.
type ato struct {
	ID   int64  `json:"id"`
	User string `json:"user,omitempty"`
	At   int64  `json:"at,omitempty"`
}

// A bot não lista o grupo inteiro. Aprende o @ quando a pessoa fala, e de vez
// em quando confere de novo só quem é da matilha e ainda está no grupo.
const atosEvery = 6 * time.Hour

func (b *Bot) noteUser(m *Message) {
	if b == nil || m == nil || m.From == nil || m.From.IsBot {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == nil {
		return
	}
	steam := b.steamDeLocked(b.view, *m.From)
	if steam == "" {
		return
	}
	if b.state.Atos == nil {
		b.state.Atos = map[string]ato{}
	}
	cur := b.state.Atos[steam]
	if cur.ID == m.From.ID && cur.User == m.From.Username {
		return
	}
	b.state.Atos[steam] = ato{ID: m.From.ID, User: m.From.Username, At: time.Now().Unix()}
	b.syncAtos()
	b.saveState()
}

// syncAtos copia os @ para leitura sem trava. Precisa de b.mu travado.
func (b *Bot) syncAtos() {
	m := make(map[string]ato, len(b.state.Atos))
	for steam, a := range b.state.Atos {
		m[steam] = a
	}
	b.atos.Store(&m)
}

func (b *Bot) steamDeLocked(v *stats.View, u User) string {
	if b.state != nil {
		if id := b.state.Links[strconv.FormatInt(u.ID, 10)]; id != "" {
			return id
		}
	}
	if v == nil {
		return ""
	}
	uid := strconv.FormatInt(u.ID, 10)
	for _, p := range append(slices.Clone(v.Players), v.Companions...) {
		if p == nil || p.Telegram == "" {
			continue
		}
		if p.Telegram == uid || (u.Username != "" && strings.EqualFold(p.Telegram, u.Username)) {
			return p.ID
		}
	}
	return ""
}

func (b *Bot) refreshAtos(ctx context.Context, v *stats.View) {
	if b == nil || b.TG == nil || v == nil {
		return
	}
	b.mu.Lock()
	if b.state == nil || (b.state.AtosAt > 0 && time.Since(time.Unix(b.state.AtosAt, 0)) < atosEvery) {
		b.mu.Unlock()
		return
	}
	var chats []int64
	for id := range b.state.Chats {
		if id < 0 {
			chats = append(chats, id)
		}
	}
	known := map[int64]string{}
	for steam, a := range b.state.Atos {
		if a.ID != 0 {
			known[a.ID] = steam
		}
	}
	for tg, steam := range b.state.Links {
		if id, err := strconv.ParseInt(tg, 10, 64); err == nil && id != 0 {
			known[id] = steam
		}
	}
	b.mu.Unlock()
	if len(chats) == 0 {
		return
	}

	pack := map[string]bool{}
	for _, p := range v.Players {
		if p != nil {
			pack[p.ID] = true
		}
	}
	type seen struct {
		u  User
		in bool
	}
	got := map[int64]seen{}
	answered := false
	for _, chat := range chats {
		admins, err := b.TG.Admins(ctx, chat)
		if err != nil {
			continue
		}
		answered = true
		for _, u := range admins {
			if u.ID == 0 || u.IsBot {
				continue
			}
			got[u.ID] = seen{u: u, in: true}
		}
	}
	for id, steam := range known {
		if !pack[steam] {
			continue
		}
		if _, ok := got[id]; ok {
			continue
		}
		var u User
		in := false
		for _, chat := range chats {
			cu, status, err := b.TG.Member(ctx, chat, id)
			if err != nil {
				continue
			}
			answered = true
			u = cu
			if status == "creator" || status == "administrator" || status == "member" || status == "restricted" {
				in = true
				break
			}
		}
		if u.ID != 0 {
			got[u.ID] = seen{u: u, in: in}
		}
	}
	if !answered {
		return
	}

	now := time.Now().Unix()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Atos == nil {
		b.state.Atos = map[string]ato{}
	}
	for steam := range b.state.Atos {
		if !pack[steam] {
			delete(b.state.Atos, steam)
		}
	}
	for id, s := range got {
		if !s.in {
			for steam, a := range b.state.Atos {
				if a.ID == id {
					delete(b.state.Atos, steam)
				}
			}
			continue
		}
		steam := b.steamDeLocked(v, s.u)
		if steam == "" || !pack[steam] {
			continue
		}
		b.state.Atos[steam] = ato{ID: s.u.ID, User: s.u.Username, At: now}
	}
	b.state.AtosAt = now
	b.syncAtos()
	b.saveState()
}

// atUser é o @ visto no grupo, ou o que está na lista. Sem número no começo.
func (b *Bot) atUser(v *stats.View, id string) string {
	if b != nil {
		if m := b.atos.Load(); m != nil {
			if a, ok := (*m)[id]; ok && usernameOK(a.User) {
				return a.User
			}
		}
	}
	if v != nil {
		if p := v.ByID[id]; p != nil && usernameOK(p.Telegram) {
			return p.Telegram
		}
	}
	return ""
}

func usernameOK(s string) bool {
	if len(s) < 5 || len(s) > 32 || (s[0] >= '0' && s[0] <= '9') {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

// tgDe prefere o id numérico visto no grupo. É ele que faz o Telegram marcar a pessoa.
func (b *Bot) tgDe(v *stats.View, id string) string {
	if b == nil || id == "" {
		return ""
	}
	var num int64
	var user string
	if m := b.atos.Load(); m != nil {
		if a, ok := (*m)[id]; ok {
			num, user = a.ID, a.User
		}
	}
	if num != 0 {
		return strconv.FormatInt(num, 10)
	}
	if tg := b.linkFor(id); tg != "" {
		return tg
	}
	if user != "" {
		return user
	}
	if v != nil {
		if p := v.ByID[id]; p != nil {
			return p.Telegram
		}
	}
	return ""
}

func (b *Bot) comMencoes(text string) string {
	if b == nil || text == "" {
		return text
	}
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	if v == nil {
		return text
	}
	for _, p := range append(slices.Clone(v.Players), v.Companions...) {
		if p == nil || p.Name == "" {
			continue
		}
		bold := "<b>" + esc(p.Name) + "</b>"
		got := b.who(v, p.ID)
		if got == "" || got == bold {
			continue
		}
		text = strings.ReplaceAll(text, bold, got)
	}
	return text
}

func (b *Bot) paceParty(ctx context.Context) {
	if b == nil || b.PartyGap <= 0 {
		return
	}
	b.mu.Lock()
	last := b.lastParty
	gap := b.PartyGap
	b.mu.Unlock()
	if !last.IsZero() {
		if wait := gap - time.Since(last); wait > 0 {
			sleep(ctx, wait)
		}
	}
	b.mu.Lock()
	b.lastParty = time.Now()
	b.mu.Unlock()
}
