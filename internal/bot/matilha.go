package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
)

// /matilha põe a própria pessoa na matilha, sem esperar alguém mexer no friends.json.
// Só entra quem está num grupo que assinou a Perfeitinha (ou um admin). A entrada vai para
// DATA_DIR/matilha.json, e o OnJoin faz o site buscar a pessoa no Leetify na hora.

const (
	// joinTries é quantos /matilha com link uma pessoa manda a cada joinWindow (cada um chama a Steam).
	joinTries  = 5
	joinWindow = 10 * time.Minute
)

func matilhaHelp() string {
	return "<b>Entrar na matilha</b>\n" +
		"Manda <code>/matilha</code> com o link do seu perfil da Steam:\n" +
		"<code>/matilha https://steamcommunity.com/id/seuapelido</code>\n" +
		"Se quiser outro nick no site, põe depois do link: <code>/matilha link Nick</code>\n\n" +
		"Só vale pra quem está no grupo da matilha. Antes, entra uma vez em leetify.com com a Steam e deixa o perfil público, senão o site não acha seus números."
}

func (b *Bot) cmdMatilha(ctx context.Context, m *Message, arg string, v *stats.View) {
	reply := func(text string) { b.send(ctx, m.Chat.ID, text, m.MessageID) }
	if b.Joined == nil {
		reply("Entrar pela bot está desligado agora. Fala com o Zuza.")
		return
	}
	if m.From == nil || m.From.IsBot {
		return
	}
	admin := b.Admins[m.From.ID]
	fields := strings.Fields(arg)
	if len(fields) >= 1 && strings.EqualFold(fields[0], "tirar") {
		if !admin {
			reply("Só admin tira alguém da matilha.")
			return
		}
		reply(b.matilhaTirar(strings.Join(fields[1:], " ")))
		return
	}
	if !admin {
		if p := b.linkedSteam(m.From, v); p != "" {
			name := "alguém da matilha"
			if v != nil && v.ByID[p] != nil {
				name = v.ByID[p].Name
			}
			reply("Você já está na matilha como <b>" + esc(name) + "</b>.")
			return
		}
	}
	if len(fields) == 0 {
		reply(matilhaHelp())
		return
	}
	if !admin && !b.inGroup(ctx, m.From.ID) {
		reply("Só quem está no grupo da matilha entra por aqui. Entra no grupo e manda de novo.")
		return
	}
	if !b.joinAllowed(m.From.ID, time.Now()) {
		reply("Calma, muitas tentativas seguidas. Tenta de novo daqui a pouco.")
		return
	}
	id, vanity, ok := friends.SteamRef(fields[0])
	if !ok {
		reply("Não entendi esse link. Manda o link do seu perfil da Steam, tipo https://steamcommunity.com/id/seuapelido ou https://steamcommunity.com/profiles/7656119...")
		return
	}
	if vanity != "" {
		if b.Steam == nil {
			reply("Agora não consigo ler link com apelido. Manda o link com o número (steamcommunity.com/profiles/7656119...).")
			return
		}
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		got, err := b.Steam.ResolveVanity(sctx, vanity)
		cancel()
		if errors.Is(err, steam.ErrNoVanity) {
			reply("A Steam não achou esse perfil. Confere o link.")
			return
		}
		if err != nil {
			b.Log.Warn("steam: apelido não resolvido", "err", err)
			reply("A Steam não respondeu agora. Tenta de novo em um minuto, ou manda o link com o número (steamcommunity.com/profiles/7656119...).")
			return
		}
		id = got
	}
	if !friends.ValidSteam64(id) {
		reply("Esse perfil não parece de uma conta da Steam. Confere o link.")
		return
	}
	nick := friends.CleanName(strings.Join(fields[1:], " "))
	if nick == "" && b.Steam != nil {
		sctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		players, err := b.Steam.Summaries(sctx, []string{id})
		cancel()
		if err == nil {
			nick = friends.CleanName(players[id].PersonaName)
		}
	}
	if nick == "" {
		reply("Não consegui o seu nome na Steam. Manda de novo com o nick depois do link: <code>/matilha link Nick</code>")
		return
	}

	uid := strconv.FormatInt(m.From.ID, 10)
	mem := friends.Member{Friend: friends.Friend{Nome: nick, Steam64ID: id}, By: m.From.ID, At: time.Now()}
	// Quem entra por si mesmo já fica ligado ao Telegram. Admin pode pôr outra pessoa, então a
	// entrada dele não liga conta nenhuma: quem entrou manda /eusou depois.
	self := !admin
	if self {
		mem.Telegram = uid
	}
	if err := b.Joined.Add(mem, b.Base, admin); err != nil {
		reply(joinRefusal(err, id, v))
		return
	}
	if self {
		b.mu.Lock()
		if b.state.Links == nil {
			b.state.Links = map[string]string{}
		}
		b.state.Links[uid] = id
		b.syncLinks()
		if b.state.Atos == nil {
			b.state.Atos = map[string]ato{}
		}
		b.state.Atos[id] = ato{ID: m.From.ID, User: m.From.Username, At: time.Now().Unix()}
		b.syncAtos()
		delete(b.members, m.From.ID)
		b.saveState()
		b.mu.Unlock()
	}
	b.Log.Info("entrou na matilha pela bot", "nome", nick, "steam64", id, "por", m.From.ID)
	if b.OnJoin != nil {
		b.OnJoin()
	}
	who := "Você entrou"
	if !self {
		who = "Entrou"
	}
	reply(who + " na matilha como <b>" + esc(nick) + "</b> 🐾\n" +
		"Em alguns minutos aparece no site, com a Nota do Grupo e as partidas.\n" +
		"Se não aparecer número nenhum, entra em leetify.com com a Steam e deixa o perfil público.")
}

func joinRefusal(err error, id string, v *stats.View) string {
	switch {
	case errors.Is(err, friends.ErrAlready):
		if v != nil && v.ByID[id] != nil && !v.ByID[id].Guest {
			return "<b>" + esc(v.ByID[id].Name) + "</b> já está na matilha. Se é você, manda /eusou no meu privado."
		}
		return "Essa conta já está na matilha. Se é você, manda /eusou no meu privado."
	case errors.Is(err, friends.ErrNameTaken):
		return "Esse nick já é de outra pessoa da matilha. Manda de novo com outro depois do link: <code>/matilha link Nick</code>"
	case errors.Is(err, friends.ErrOnePerAccount):
		return "Sua conta do Telegram já colocou alguém na matilha."
	case errors.Is(err, friends.ErrFull):
		return "A lista de quem entrou pela bot está cheia. Fala com o Zuza."
	}
	return "Não consegui salvar agora. Tenta de novo daqui a pouco."
}

// matilhaTirar tira quem entrou pela bot, pelo nick ou pelo steam64. Quem está no friends.json
// só sai mexendo no arquivo.
func (b *Bot) matilhaTirar(who string) string {
	who = strings.TrimSpace(who)
	if who == "" {
		return "Manda <code>/matilha tirar nick</code>."
	}
	var target *friends.Member
	for _, x := range b.Joined.List() {
		if x.Steam64ID == who || strings.EqualFold(x.Nome, friends.CleanName(who)) {
			target = &x
			break
		}
	}
	if target == nil {
		return "Não achei esse nick entre quem entrou pela bot. Quem está no friends.json só sai pelo arquivo."
	}
	got, ok, err := b.Joined.Remove(target.Steam64ID)
	if err != nil {
		return "Não consegui salvar agora."
	}
	if !ok {
		return "Essa pessoa já tinha saído."
	}
	b.mu.Lock()
	for tg, steam := range b.state.Links {
		if steam == got.Steam64ID {
			delete(b.state.Links, tg)
		}
	}
	delete(b.state.Atos, got.Steam64ID)
	b.syncLinks()
	b.syncAtos()
	b.saveState()
	b.mu.Unlock()
	if b.OnJoin != nil {
		b.OnJoin()
	}
	return "Tirei <b>" + esc(got.Nome) + "</b> da matilha."
}

// inGroup diz se a pessoa está em algum grupo que assinou a Perfeitinha. Sem cache: entrar
// na matilha é raro, e quem saiu do grupo não pode entrar com a resposta antiga.
func (b *Bot) inGroup(ctx context.Context, user int64) bool {
	b.mu.Lock()
	var groups []int64
	for id := range b.state.Chats {
		if id < 0 {
			groups = append(groups, id)
		}
	}
	b.mu.Unlock()
	for _, g := range groups {
		st, err := b.TG.MemberStatus(ctx, g, user)
		if err != nil {
			continue
		}
		if st == "creator" || st == "administrator" || st == "member" || st == "restricted" {
			return true
		}
	}
	return false
}

func (b *Bot) joinAllowed(user int64, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.joinHits == nil {
		b.joinHits = map[int64][]time.Time{}
	}
	var keep []time.Time
	for _, t := range b.joinHits[user] {
		if now.Sub(t) < joinWindow {
			keep = append(keep, t)
		}
	}
	if len(keep) >= joinTries {
		b.joinHits[user] = keep
		return false
	}
	b.joinHits[user] = append(keep, now)
	return true
}
