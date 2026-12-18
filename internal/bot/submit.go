package bot

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

const (
	// O Telegram só deixa bot baixar arquivo de até 20 MB.
	tgDownloadMax = 20 << 20
	// passTTL é quanto tempo vale o link do formulário do site.
	passTTL = 2 * time.Hour
	// titleWindow é quanto tempo depois de mandar a pessoa ainda pode dar nome ao clipe só escrevendo.
	titleWindow = 15 * time.Minute
)

func userName(u *User) string {
	if u == nil {
		return ""
	}
	if u.Username != "" {
		return "@" + u.Username
	}
	return u.FirstName
}

// linkedSteam devolve o steam64 de quem é essa conta do Telegram: pelo /eusou
// ou pelo campo telegram do friends.json.
func (b *Bot) linkedSteam(u *User, v *stats.View) string {
	if u == nil {
		return ""
	}
	if isDCUser(u.ID) {
		return b.dcLinked(u.ID)
	}
	b.mu.Lock()
	id := b.state.Links[strconv.FormatInt(u.ID, 10)]
	b.mu.Unlock()
	if id != "" {
		return id
	}
	if v == nil {
		return ""
	}
	uid := strconv.FormatInt(u.ID, 10)
	for _, p := range v.Players {
		if p.Telegram == "" {
			continue
		}
		if p.Telegram == uid || (u.Username != "" && strings.EqualFold(p.Telegram, u.Username)) {
			return p.ID
		}
	}
	return ""
}

// PrivateChat é o chat privado de quem se ligou a esse steam64 pelo /eusou.
// O id sai do estado da bot; não há id fixo no código. @ não serve: o Telegram
// manda mensagem privada pelo id numérico.
func (b *Bot) PrivateChat(steam string) (int64, bool) {
	id, err := strconv.ParseInt(b.linkFor(steam), 10, 64)
	if err != nil || id == 0 {
		return 0, false
	}
	return id, true
}

// linkFor é o id do Telegram ligado a um steam64 pelo /eusou. Lê sem travar b.mu.
func (b *Bot) linkFor(steam string) string {
	m := b.links.Load()
	if m == nil {
		return ""
	}
	return (*m)[steam]
}

// syncLinks copia os vínculos para leitura sem trava. Precisa de b.mu travado.
func (b *Bot) syncLinks() {
	m := make(map[string]string, len(b.state.Links))
	for tg, steam := range b.state.Links {
		m[steam] = tg
	}
	b.links.Store(&m)
}

// canSubmit: admin, quem já está ligado a alguém da matilha, ou quem está num
// grupo que assinou a Perfeitinha. A resposta do grupo fica guardada um tempo.
func (b *Bot) canSubmit(ctx context.Context, u *User, v *stats.View) bool {
	if u == nil || u.IsBot {
		return false
	}
	if b.Admins[u.ID] || b.linkedSteam(u, v) != "" {
		return true
	}
	now := time.Now()
	b.mu.Lock()
	if b.members == nil {
		b.members = map[int64]memberCache{}
	}
	if c, ok := b.members[u.ID]; ok && now.Before(c.until) {
		b.mu.Unlock()
		return c.ok
	}
	var groups []int64
	for id := range b.state.Chats {
		if id < 0 {
			groups = append(groups, id)
		}
	}
	b.mu.Unlock()
	ok := false
	for _, g := range groups {
		st, err := b.TG.MemberStatus(ctx, g, u.ID)
		if err != nil {
			continue
		}
		if st == "creator" || st == "administrator" || st == "member" || st == "restricted" {
			ok = true
			break
		}
	}
	ttl := 2 * time.Minute
	if ok {
		ttl = 6 * time.Hour
	}
	b.mu.Lock()
	b.members[u.ID] = memberCache{ok: ok, until: now.Add(ttl)}
	b.mu.Unlock()
	return ok
}

type memberCache struct {
	ok    bool
	until time.Time
}

const denyText = "Só quem está no grupo da matilha pode mandar clipe. Se você está lá, manda /eusou seunick no privado comigo e tenta de novo."

func (b *Bot) formURL(u *User) string {
	if b.Subs == nil || u == nil {
		return ""
	}
	return b.Site + "/enviar?t=" + url.QueryEscape(b.Subs.Sign(u.ID, userName(u), time.Now().Add(passTTL)))
}

func (b *Bot) deepLink(param string) string {
	if b.username == "" {
		return ""
	}
	return "https://t.me/" + b.username + "?start=" + param
}

// cmdEnviar explica como mandar. Respondendo um vídeo ou link com /enviar, já manda.
func (b *Bot) cmdEnviar(ctx context.Context, m *Message, arg string, v *stats.View) {
	if b.Subs == nil {
		b.send(ctx, m.Chat.ID, "O envio de clipe está desligado agora.", m.MessageID)
		return
	}
	if m.VideoFile() != nil {
		b.submitVideo(ctx, m, m, arg, v)
		return
	}
	if r := m.ReplyTo; r != nil {
		if r.VideoFile() != nil {
			b.submitVideo(ctx, m, r, arg, v)
			return
		}
		if link, rest, ok := subs.FindLink(r.Text + " " + r.Caption); ok {
			b.submitLink(ctx, m, link, firstNonEmpty(arg, rest), v)
			return
		}
	}
	if link, rest, ok := subs.FindLink(arg); ok {
		b.submitLink(ctx, m, link, rest, v)
		return
	}
	if m.Chat.Type != "private" {
		o := Out{Text: "Pra mandar um clipe pro site:\n• aqui no grupo, responde o vídeo ou o link com <b>mande a perfeitinha</b>\n• ou me chama no privado e manda lá"}
		if dl := b.deepLink("enviar"); dl != "" {
			o.KB = Keyboard{{{Text: "Mandar no privado", URL: dl}}}
		}
		b.sendOut(ctx, m.Chat.ID, o, m.MessageID)
		return
	}
	if !b.canSubmit(ctx, m.From, v) {
		b.send(ctx, m.Chat.ID, denyText, m.MessageID)
		return
	}
	text := "<b>Manda o clipe aqui mesmo</b>\n\n" +
		"• <b>Vídeo:</b> arrasta o arquivo pra cá (até 20 MB). A legenda vira o título.\n" +
		"• <b>Link:</b> cola o link do " + esc(subs.LinkHosts()) + ".\n" +
		"• <b>Vídeo maior:</b> usa o formulário do site no botão abaixo. O link vale 2 horas e é só seu.\n\n" +
		"Ele aparece em " + b.Site + "/clips na hora. Pra mostrar pra galera, usa o Encaminhar do site ou me chama em qualquer chat com @" + b.username + "."
	if b.linkedSteam(m.From, v) == "" {
		text += "\n\nDica: manda /eusou seunick e o clipe já sai no seu nome."
	}
	o := Out{Text: text, KB: Keyboard{{{Text: "Mandar pelo site", URL: b.formURL(m.From)}}, {{Text: "Menu", Data: "c:menu"}}}}
	b.sendOut(ctx, m.Chat.ID, o, m.MessageID)
}

// captionTitle ignora a legenda quando ela é só o comando.
func pedePerfeitinha(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, " \t.!?…")
	return s == "mande a perfeitinha" || s == "manda a perfeitinha"
}

func captionTitle(c string) string {
	c = strings.TrimSpace(c)
	if pedePerfeitinha(c) {
		return ""
	}
	if strings.HasPrefix(c, "/") {
		_, rest, _ := strings.Cut(c, " ")
		return rest
	}
	return c
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// submitVideo baixa o vídeo de src e guarda. m é a mensagem a responder.
func (b *Bot) submitVideo(ctx context.Context, m, src *Message, title string, v *stats.View) {
	if b.Subs == nil {
		return
	}
	f := src.VideoFile()
	if f == nil {
		return
	}
	if !b.canSubmit(ctx, m.From, v) {
		b.send(ctx, m.Chat.ID, denyText, m.MessageID)
		return
	}
	if f.FileSize > tgDownloadMax {
		o := Out{Text: "Esse vídeo passa de 20 MB, que é o máximo que o Telegram deixa um bot baixar. Manda pelo formulário do site, que aceita até 90 MB."}
		if u := b.formURL(m.From); u != "" && m.Chat.Type == "private" {
			o.KB = Keyboard{{{Text: "Mandar pelo site", URL: u}}}
		}
		b.sendOut(ctx, m.Chat.ID, o, m.MessageID)
		return
	}
	dctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	path, err := b.TG.FilePath(dctx, f.FileID)
	if err != nil {
		b.Log.Warn("getFile falhou", "err", err)
		b.send(ctx, m.Chat.ID, "Não consegui baixar o vídeo do Telegram. Tenta de novo daqui a pouco.", m.MessageID)
		return
	}
	rc, err := b.TG.Download(dctx, path)
	if err != nil {
		b.Log.Warn("download do telegram falhou", "err", err)
		b.send(ctx, m.Chat.ID, "Não consegui baixar o vídeo do Telegram. Tenta de novo daqui a pouco.", m.MessageID)
		return
	}
	defer rc.Close()
	c, err := b.Subs.Add(subs.Clip{
		SteamID: b.linkedSteam(m.From, v),
		Title:   firstNonEmpty(title, captionTitle(src.Caption)),
		TGFile:  f.FileID,
		MixID:   b.clipMix(m.From),
		By:      m.From.ID,
		ByName:  userName(m.From),
	}, rc, tgDownloadMax, time.Now())
	if err != nil {
		b.sendSubmitError(ctx, m, err)
		return
	}
	b.afterSubmit(ctx, m, c, v)
}

func (b *Bot) submitLink(ctx context.Context, m *Message, link, title string, v *stats.View) {
	if b.Subs == nil {
		return
	}
	if !b.canSubmit(ctx, m.From, v) {
		b.send(ctx, m.Chat.ID, denyText, m.MessageID)
		return
	}
	for _, c := range b.Subs.List() {
		if c.Link == link {
			b.send(ctx, m.Chat.ID, "Esse link já está no site: "+b.Site+web.SubPath(v, c), m.MessageID)
			return
		}
	}
	c, err := b.Subs.Add(subs.Clip{
		SteamID: b.linkedSteam(m.From, v),
		Title:   title,
		Link:    link,
		MixID:   b.clipMix(m.From),
		By:      m.From.ID,
		ByName:  userName(m.From),
	}, nil, 0, time.Now())
	if err != nil {
		b.sendSubmitError(ctx, m, err)
		return
	}
	b.afterSubmit(ctx, m, c, v)
}

func (b *Bot) sendSubmitError(ctx context.Context, m *Message, err error) {
	msg := "Deu ruim pra guardar o clipe. Tenta de novo daqui a pouco."
	switch {
	case errors.Is(err, subs.ErrTooMany):
		msg = fmt.Sprintf("Você já mandou %d clipes nas últimas 24 horas. Segura um pouco.", subs.PerDay)
	case errors.Is(err, subs.ErrNotVideo):
		msg = "Isso não parece vídeo. Manda em MP4, MOV ou WebM."
	case errors.Is(err, subs.ErrTooBig):
		msg = "O vídeo passou do limite."
	case errors.Is(err, subs.ErrBadLink):
		msg = "Não aceito esse link. Vale " + subs.LinkHosts() + "."
	default:
		b.Log.Warn("não consegui guardar o clipe", "err", err)
	}
	b.send(ctx, m.Chat.ID, msg, m.MessageID)
}

// afterSubmit confirma, pergunta de quem é a jogada se precisar e atualiza o site.
func (b *Bot) afterSubmit(ctx context.Context, m *Message, c subs.Clip, v *stats.View) {
	b.mu.Lock()
	if b.lastSub == nil {
		b.lastSub = map[int64]lastSub{}
	}
	b.lastSub[m.From.ID] = lastSub{id: c.ID, at: time.Now()}
	b.mu.Unlock()
	if b.OnSubs != nil {
		b.OnSubs()
	}
	b.sendOut(ctx, m.Chat.ID, b.subCard(c, v, m.Chat.Type == "private"), m.MessageID)
}

type lastSub struct {
	id string
	at time.Time
}

func (b *Bot) subCard(c subs.Clip, v *stats.View, private bool) Out {
	title := c.Title
	if title == "" {
		title = "Sem título"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Recebi <b>%s</b>\nJá está no site: %s%s", esc(title), b.Site, web.SubPath(v, c))
	if c.SteamID != "" && v != nil && v.ByID[c.SteamID] != nil {
		fmt.Fprintf(&sb, "\nJogada de <b>%s</b>.", esc(v.ByID[c.SteamID].Name))
	}
	if c.MixID != "" {
		sb.WriteString("\nEntrou na página do mix: " + b.Site + "/mix/" + c.MixID)
	}
	if private && c.Title == "" {
		sb.WriteString("\n\nQuer dar um nome? É só escrever agora.")
	}
	var kb Keyboard
	if c.SteamID == "" && v != nil {
		sb.WriteString("\n\nDe quem é a jogada?")
		kb = append(kb, ownerKB(v, "w:"+c.ID+":")...)
	}
	if c.MixID != "" {
		kb = append(kb, []Button{{Text: "Não é do mix", Data: "u:" + c.ID}})
	}
	kb = append(kb, []Button{{Text: "Ver no site", URL: b.Site + web.SubPath(v, c)}, {Text: "Apagar", Data: "x:" + c.ID}})
	return Out{Text: sb.String(), KB: kb}
}

// ownerKB lista a matilha em botões de três por linha.
func ownerKB(v *stats.View, prefix string) Keyboard {
	var kb Keyboard
	var row []Button
	for _, p := range v.Players {
		row = append(row, Button{Text: p.Name, Data: prefix + p.ID})
		if len(row) == 3 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	return kb
}

// maybeTitle usa o texto solto no privado como título do último clipe, se for logo depois de mandar.
func (b *Bot) maybeTitle(ctx context.Context, m *Message, v *stats.View) bool {
	if b.Subs == nil || m.From == nil {
		return false
	}
	b.mu.Lock()
	last, ok := b.lastSub[m.From.ID]
	if ok {
		delete(b.lastSub, m.From.ID)
	}
	b.mu.Unlock()
	if !ok || time.Since(last.at) > titleWindow {
		return false
	}
	c, err := b.Subs.Update(last.id, func(c *subs.Clip) { c.Title = m.Text })
	if err != nil {
		return false
	}
	if b.OnSubs != nil {
		b.OnSubs()
	}
	b.send(ctx, m.Chat.ID, "Nome salvo: <b>"+esc(c.Title)+"</b>", m.MessageID)
	return true
}

// subCallback trata "w:id:steam" (de quem é), "u:id" (não é do mix) e "x:id" (apagar). Só quem mandou ou admin mexe.
func (b *Bot) subCallback(ctx context.Context, q *CallbackQuery, kind, arg string, v *stats.View) string {
	if b.Subs == nil {
		return ""
	}
	id, steam, _ := strings.Cut(arg, ":")
	c, ok := b.Subs.Get(id)
	if !ok {
		return "Esse clipe não existe mais."
	}
	if q.From == nil || (q.From.ID != c.By && !b.Admins[q.From.ID]) {
		return "Só quem mandou o clipe pode mexer nele."
	}
	switch kind {
	case "w":
		if v == nil || v.ByID[steam] == nil {
			return "Não achei essa pessoa."
		}
		c, err := b.Subs.Update(id, func(c *subs.Clip) { c.SteamID = steam })
		if err != nil {
			return "Não consegui salvar."
		}
		if b.OnSubs != nil {
			b.OnSubs()
		}
		b.replace(ctx, q.Message, b.subCard(c, v, false))
		return "Marquei como jogada de " + v.ByID[steam].Name
	case "u":
		c, err := b.Subs.Update(id, func(c *subs.Clip) { c.MixID = "" })
		if err != nil {
			return "Não consegui salvar."
		}
		if b.OnSubs != nil {
			b.OnSubs()
		}
		b.replace(ctx, q.Message, b.subCard(c, v, false))
		return "Tirei do mix"
	case "x":
		if err := b.Subs.Delete(id); err != nil {
			return "Não consegui apagar."
		}
		if b.OnSubs != nil {
			b.OnSubs()
		}
		b.replace(ctx, q.Message, Out{Text: "Clipe apagado"})
		return "Apagado"
	}
	return ""
}

// cmdEuSou liga a conta do Telegram a um nick da matilha.
func (b *Bot) cmdEuSou(ctx context.Context, chat Chat, from *User, arg string, v *stats.View, edit *Message) string {
	if v == nil {
		return "Ainda tô carregando a matilha. Tenta de novo em um minuto."
	}
	if from == nil {
		return ""
	}
	if strings.TrimSpace(arg) == "" {
		o := Out{Text: "Quem é você na matilha?", KB: ownerKB(v, "e:")}
		if edit != nil {
			b.replace(ctx, edit, o)
		} else {
			b.sendOut(ctx, chat.ID, o, 0)
		}
		return ""
	}
	p := v.FindPlayer(arg)
	if p == nil || p.Guest {
		return "Não achei esse nick na matilha. Manda /eusou sem nada pra escolher na lista."
	}
	uid := strconv.FormatInt(from.ID, 10)
	if p.Telegram != "" && p.Telegram != uid && !strings.EqualFold(p.Telegram, from.Username) && !b.Admins[from.ID] {
		return "Esse nick já está ligado a outra conta do Telegram."
	}
	b.mu.Lock()
	for tg, steam := range b.state.Links {
		if steam == p.ID && tg != uid && !b.Admins[from.ID] {
			b.mu.Unlock()
			return "Esse nick já está ligado a outra conta do Telegram. Fala com o Zuza se for engano."
		}
	}
	if b.state.Links == nil {
		b.state.Links = map[string]string{}
	}
	b.state.Links[uid] = p.ID
	b.syncLinks()
	if b.state.Atos == nil {
		b.state.Atos = map[string]ato{}
	}
	b.state.Atos[p.ID] = ato{ID: from.ID, User: from.Username, At: time.Now().Unix()}
	b.syncAtos()
	delete(b.members, from.ID)
	b.saveState()
	b.mu.Unlock()
	text := "Fechado, você é <b>" + esc(p.Name) + "</b>\nAgora eu te marco nos clipes, e o que você mandar já sai no seu nome."
	if b.Codes != nil {
		if _, ok := b.Codes.Get(p.ID); !ok {
			text += "\n\n🎬 <b>Próximo passo:</b> manda /configurar aqui no meu privado para as suas partidas virarem clipe sozinhas e chegarem aqui."
		}
	}
	if edit != nil {
		b.replace(ctx, edit, Out{Text: text})
		return ""
	}
	return text
}
