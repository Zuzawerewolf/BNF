package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// Fase 2 do Discord: mix, placar, envio de clipe, clipes automáticos, pedido de gravação,
// Overwatch e cheater. A lógica é a do Telegram; quem clica no Discord entra nela como um User
// de id negativo (-snowflake), que nunca chega ao Telegram (errDiscordUser) e é reconhecido
// pelo /eusou do Discord (dcLinked). O mix é um lobby só: o cartão sai no grupo do Telegram e no
// canal do Discord, e quem entra por qualquer um dos dois cai na mesma lista.

// dcFloor separa os ids: grupo do Telegram é -100… com 13 dígitos; o usuário do Discord vira
// -snowflake, com 17 a 19.
const dcFloor = -1_000_000_000_000_000

var errDiscordUser = errors.New("usuário do Discord não existe no Telegram")

func isDCUser(id int64) bool { return id < dcFloor }

// dcUser é quem clicou no Discord, do jeito que a lógica do Telegram entende.
func dcUser(id, name string) *User {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return nil
	}
	return &User{ID: -n, FirstName: name}
}

// dcID é o id do Discord de um User de lá.
func dcID(id int64) string { return strconv.FormatInt(-id, 10) }

// dcLinked é o steam64 de quem mandou /eusou no Discord.
func (b *Bot) dcLinked(id int64) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == nil || b.state.Discord == nil {
		return ""
	}
	return b.state.Discord.Links[dcID(id)]
}

// dcFrom é quem fez a interação, com o apelido do servidor quando tem.
func dcFrom(i *discordgo.InteractionCreate) *User {
	var du *discordgo.User
	name := ""
	if i.Member != nil && i.Member.User != nil {
		du, name = i.Member.User, i.Member.Nick
	} else if i.User != nil {
		du = i.User
	}
	if du == nil {
		return nil
	}
	return dcUser(du.ID, cmp.Or(name, du.GlobalName, du.Username))
}

// --- Mix ---

// dcMixChat é o grupo do Telegram cujo mix aparece no Discord: o da Central do Abalo ou, sem
// ela, o único grupo assinado.
func (b *Bot) dcMixChat() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == nil {
		return 0
	}
	if a := b.state.Abalo; a != nil && a.Chat != 0 {
		return a.Chat
	}
	var g []int64
	for id := range b.state.Chats {
		if id < 0 && !isDCUser(id) {
			g = append(g, id)
		}
	}
	if len(g) == 1 {
		return g[0]
	}
	return 0
}

// discordMixCmd é o /mix do Discord: marca, mostra, põe e tira gente do mix do grupo.
func (b *Bot) discordMixCmd(ctx context.Context, channel, arg string, u *User, v *stats.View) Out {
	if b.Mixes == nil {
		return Out{Text: "O mix está desligado agora."}
	}
	chat := b.dcMixChat()
	if chat == 0 {
		return Out{Text: "O mix anda junto com o grupo do Telegram, e ainda não tem grupo escolhido."}
	}
	now := time.Now().UTC()
	word, rest, _ := strings.Cut(arg, " ")
	switch w := strings.ToLower(word); {
	case w == "ajuda" || w == "help" || w == "?":
		return Out{Text: mixHelp()}
	case isHourWord(w):
		return Out{Text: "O Sugerir horário fica no Telegram por enquanto."}
	}
	cur, active := b.Mixes.Active(chat, now)
	switch strings.ToLower(word) {
	case "add", "+", "bota", "põe", "poe", "tira", "-":
		if !active {
			return Out{Text: "Não tem mix aberto. Marca um com <code>/mix hoje 22h</code>."}
		}
		removing := word == "tira" || word == "-"
		var names []string
		for _, n := range strings.Split(rest, ",") {
			if n = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n), "@")); n != "" {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			return Out{Text: "Manda o nome junto: <code>/mix add Fulano, Ciclano</code>."}
		}
		updated, err := b.Mixes.Update(cur.ID, func(x *mix.Mix) error {
			for _, n := range names {
				var err error
				if removing {
					err = x.Leave(0, n)
				} else {
					p := mix.Player{Name: n, Rating: rating(v, "")}
					if v != nil {
						if fp := v.FindPlayer(n); fp != nil {
							p = mix.Player{Name: fp.Name, Steam: fp.ID, Rating: rating(v, fp.ID)}
						}
					}
					err = x.Join(p)
				}
				if err != nil && !errors.Is(err, mix.ErrIn) && !errors.Is(err, mix.ErrNotIn) {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return Out{Text: mixErr(err)}
		}
		b.changedMix()
		b.postMix(ctx, updated, 0)
		return Out{Text: "Lista atualizada."}
	}
	if active {
		b.dcMixMove(ctx, cur, channel)
		text := "O cartão do mix tá aqui no canal."
		if arg != "" {
			text = "Já tem um mix valendo, o cartão tá aqui no canal. Pra marcar outro, cancela no botão Cancelar."
		}
		return Out{Text: text}
	}
	nm := mix.New(arg, now)
	nm.Chat, nm.By, nm.ByName = chat, u.ID, u.FirstName
	nm.Join(b.mixPlayer(u, v))
	b.mu.Lock()
	ds := b.discordState()
	if ds.Mixes == nil {
		ds.Mixes = map[string]DiscordMsg{}
	}
	ds.Mixes[nm.ID] = DiscordMsg{Channel: channel}
	b.mu.Unlock()
	if err := b.Mixes.Add(nm); err != nil {
		b.Log.Warn("não consegui criar o mix", "err", err)
		return Out{Text: "Não consegui marcar o mix agora. Tenta de novo daqui a pouco."}
	}
	b.changedMix()
	b.postMix(ctx, nm, 0)
	return Out{Text: "Mix marcado. O cartão saiu aqui no canal e no grupo do Telegram: quem entrar por qualquer um dos dois cai na mesma lista."}
}

// dcMixMove traz o cartão do mix para este canal (apaga o de outro canal).
func (b *Bot) dcMixMove(ctx context.Context, m mix.Mix, channel string) {
	b.mu.Lock()
	dc := b.dc
	ds := b.discordState()
	old := ds.Mixes[m.ID]
	if ds.Mixes == nil {
		ds.Mixes = map[string]DiscordMsg{}
	}
	ds.Mixes[m.ID] = DiscordMsg{Channel: channel}
	b.mu.Unlock()
	if dc != nil && old.Msg != "" {
		dc.s.ChannelMessageDelete(old.Channel, old.Msg, discordgo.WithContext(ctx))
	}
	b.discordMix(ctx, m)
}

// discordMix atualiza (ou posta) o cartão do mix no Discord.
func (b *Bot) discordMix(ctx context.Context, m mix.Mix) {
	if b.dcConn() == nil {
		return
	}
	b.discordMixOut(ctx, m, b.mixCard(m, b.mixClips(m.ID)), false)
}

// discordMixOut põe o cartão o no lugar do anterior; sem cartão ainda, posta no canal do mix
// (ou no principal). final é o último estado (expirado): só edita e esquece o cartão.
func (b *Bot) discordMixOut(ctx context.Context, m mix.Mix, o Out, final bool) {
	dc := b.dcConn()
	if dc == nil || m.Chat == 0 || m.Chat != b.dcMixChat() {
		return
	}
	b.dcMixMu.Lock()
	defer b.dcMixMu.Unlock()
	b.mu.Lock()
	ds := b.discordState()
	ref, main := ds.Mixes[m.ID], ds.Channel
	b.mu.Unlock()
	msg := b.discordMessage(dcMixKB(o))
	if ref.Msg != "" {
		err := dcEdit(ctx, dc.s, ref, msg)
		if err == nil || !dcGone(err) {
			if err != nil {
				b.Log.Info("discord: não deu para editar o mix", "err", err)
			}
			if final {
				b.dcForget(func(ds *DiscordState) { delete(ds.Mixes, m.ID) })
			}
			return
		}
	}
	if final {
		b.dcForget(func(ds *DiscordState) { delete(ds.Mixes, m.ID) })
		return
	}
	ch := cmp.Or(ref.Channel, main)
	if ch == "" {
		return
	}
	sent, err := dc.s.ChannelMessageSendComplex(ch, msg, discordgo.WithContext(ctx))
	if err != nil {
		b.Log.Warn("discord: o cartão do mix não saiu", "err", err)
		return
	}
	b.dcForget(func(ds *DiscordState) {
		if ds.Mixes == nil {
			ds.Mixes = map[string]DiscordMsg{}
		}
		ds.Mixes[m.ID] = DiscordMsg{Channel: ch, Msg: sent.ID}
		for id := range ds.Mixes {
			if id != m.ID && !b.mixAlive(id) {
				delete(ds.Mixes, id)
			}
		}
	})
}

// dcMixKB tira os botões do mix que ainda não funcionam no Discord (Sugerir horário).
func dcMixKB(o Out) Out {
	var kb Keyboard
	for _, row := range o.KB {
		var r []Button
		for _, bt := range row {
			if bt.URL != "" || !strings.HasSuffix(bt.Data, ":hr") {
				r = append(r, bt)
			}
		}
		if len(r) > 0 {
			kb = append(kb, r)
		}
	}
	o.KB = kb
	return o
}

// --- Overwatch ---

const (
	dcCaseNew  = iota // posta o cartão se o Discord ainda não tem
	dcCaseEdit        // atualiza a contagem
	dcCaseDone        // troca pelo veredito e responde com ele
)

// discordCase leva o cartão do caso do Overwatch para o canal principal do Discord.
func (b *Bot) discordCase(ctx context.Context, c overwatch.Case, mode int) {
	dc := b.dcConn()
	if dc == nil {
		return
	}
	b.mu.Lock()
	ds := b.discordState()
	ref, main := ds.Cases[c.ID], ds.Channel
	b.mu.Unlock()
	msg := b.discordMessage(b.caseCard(c, time.Now()))
	if ref.Msg != "" {
		if mode == dcCaseNew {
			return
		}
		if err := dcEdit(ctx, dc.s, ref, msg); err != nil {
			b.Log.Info("discord: não deu para editar o caso", "err", err)
		}
		if mode == dcCaseDone {
			b.discordSendTo(ctx, ref.Channel, b.discordMessage(Out{Text: verdictText(c, b.caseURL(c))}), "")
			b.dcForget(func(ds *DiscordState) { delete(ds.Cases, c.ID) })
		}
		return
	}
	if mode == dcCaseDone || main == "" {
		return
	}
	sent, err := dc.s.ChannelMessageSendComplex(main, msg, discordgo.WithContext(ctx))
	if err != nil {
		b.Log.Warn("discord: o cartão do caso não saiu", "err", err)
		return
	}
	b.dcForget(func(ds *DiscordState) {
		if ds.Cases == nil {
			ds.Cases = map[string]DiscordMsg{}
		}
		ds.Cases[c.ID] = DiscordMsg{Channel: main, Msg: sent.ID}
	})
}

// dcOverwatch é o /overwatch do Discord: o link pessoal do formulário e os casos em votação.
func (b *Bot) dcOverwatch(u *User, v *stats.View) Out {
	if b.Cases == nil || b.Subs == nil {
		return Out{Text: "O Overwatch está desligado agora."}
	}
	if v == nil {
		return Out{Text: loadingText}
	}
	who := b.markerFor(v, u)
	if who == nil {
		return Out{Text: "O Overwatch é só da matilha. Manda /eusou com o seu nick primeiro."}
	}
	now := time.Now()
	tok := b.Subs.SignFor(owStart, u.ID, who.Name, now.Add(passTTL))
	text := "<b>Overwatch</b>\n" +
		"• Abre o formulário no botão abaixo e sobe a demo (.dem, ou compactada em .zst, .bz2 ou .gz, até " + strconv.FormatInt(b.Cases.Max>>20, 10) + " MB). O link vale 2 horas e é só seu.\n" +
		"• Diz quem é o suspeito e, se der, a partida e as rodadas para olhar.\n" +
		"• O caso sai no canal e no grupo com os botões Cheater, Na dúvida e Limpo. Em 7 dias fecha pela maioria, a demo é apagada e fica só o resultado.\n" +
		fmt.Sprintf("Cada pessoa tem até %d casos em votação.", overwatch.PerUser)
	return Out{Text: text, KB: Keyboard{{{Text: "Abrir o formulário", URL: b.Site + "/overwatch/enviar?t=" + url.QueryEscape(tok)}, {Text: "Ver os casos", URL: b.Site + "/overwatch"}}}}
}

// dcCaseDemo é o "Link da demo no privado" no Discord: o link pessoal só para quem clicou.
func (b *Bot) dcCaseDemo(u *User, id string, v *stats.View) Out {
	if b.Cases == nil {
		return Out{Text: "O Overwatch está desligado agora."}
	}
	if b.markerFor(v, u) == nil {
		return Out{Text: owRefuse}
	}
	now := time.Now()
	for _, c := range b.Cases.List() {
		if c.ID != id {
			continue
		}
		if !c.Voting(now) || c.File == "" {
			return Out{Text: "A votação desse caso já fechou e a demo foi apagada."}
		}
		return Out{Text: "O link da demo é só seu e vale 2 horas.", KB: Keyboard{{{Text: "Baixar a demo", URL: b.demoURL(c, u.ID, now)}, {Text: "Ver o caso", URL: b.caseURL(c)}}}}
	}
	return Out{Text: "Não achei esse caso."}
}

// --- Clipes automáticos e pedidos de gravação ---

// dcConfigurar é o /configurar do Discord: o passo a passo e o botão que abre o formulário dos
// códigos (o Discord não deixa colar em resposta só sua; o formulário é privado).
func (b *Bot) dcConfigurar(u *User, v *stats.View) Out {
	if b.Codes == nil {
		return Out{Text: "O gravador de clipes ainda não está ligado."}
	}
	steam := b.linkedSteam(u, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		return Out{Text: "Primeiro preciso saber quem você é na matilha: manda <code>/eusou seu nick</code> e depois /configurar de novo."}
	}
	text := "🎬 <b>Clipes automáticos, " + esc(v.ByID[steam].Name) + "</b>\n" +
		"Depois disso, toda partida sua de Premier, Competitivo ou Braço Direito vira clipe sozinha: o gravador da BNF baixa a demo, acha o seu melhor lance e grava em 1080p e 120 fps. Uns 10 minutos depois, o clipe sai no canal da BNF e no site.\n\n" +
		"<b>1.</b> Abre <a href=\"" + steamCodesURL + "\">essa página da Steam</a>, logado na sua conta.\n" +
		"<b>2.</b> Em <b>Acessar o histórico de partidas</b>, clica em <b>Criar código de autenticação</b>.\n" +
		"<b>3.</b> Clica em <b>Colar os códigos</b> aqui embaixo e cola o <b>código de autenticação</b> e o <b>código da sua partida mais recente</b>.\n\n" +
		"Só você vê esta mensagem e o formulário. O código só deixa ver o seu histórico de partidas, não dá acesso à conta."
	if c, ok := b.Codes.Get(steam); ok && c.Broken == "" {
		text = "Você já está ligado desde " + c.At.In(brt).Format("02/01 15:04") + ". Pra trocar os códigos, segue abaixo.\n\n" + text
	}
	return Out{Text: text, KB: Keyboard{{{Text: "Colar os códigos", Data: "cfg"}, {Text: "Página da Steam", URL: steamCodesURL}}}}
}

// dcCodesModal abre o formulário dos códigos.
func (b *Bot) dcCodesModal(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	row := func(id, label, hint string, n int) discordgo.ActionsRow {
		return discordgo.ActionsRow{Components: []discordgo.MessageComponent{discordgo.TextInput{
			CustomID: id, Label: label, Style: discordgo.TextInputShort, Placeholder: hint, Required: true, MinLength: n, MaxLength: 60}}}
	}
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{CustomID: "cfg", Title: "Clipes automáticos", Components: []discordgo.MessageComponent{
			row("auth", "Código de autenticação", "AAAA-AAAAA-AAAA", 15),
			row("share", "Código da partida mais recente", "CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx", 34),
		}}}, discordgo.WithContext(ctx))
	if err != nil {
		b.Log.Warn("discord: o formulário não abriu", "err", err)
	}
}

// dcCodesSubmit guarda os códigos do formulário.
func (b *Bot) dcCodesSubmit(ctx context.Context, i *discordgo.InteractionCreate, u *User, v *stats.View) Out {
	if b.Codes == nil || u == nil {
		return Out{Text: "O gravador de clipes ainda não está ligado."}
	}
	var all []string
	for _, c := range i.ModalSubmitData().Components {
		if row, ok := c.(*discordgo.ActionsRow); ok {
			for _, in := range row.Components {
				if t, ok := in.(*discordgo.TextInput); ok {
					all = append(all, t.Value)
				}
			}
		}
	}
	text := strings.Join(all, " ")
	auth, share := authIn.FindString(text), shareIn.FindString(text)
	if auth == "" || share == "" {
		return Out{Text: "Não achei os dois códigos. O de autenticação é <code>AAAA-AAAAA-AAAA</code> e o da partida é <code>CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>, do jeito que a Steam mostra. Manda /configurar de novo."}
	}
	steam := b.linkedSteam(u, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		return Out{Text: "Antes, preciso saber quem você é: manda <code>/eusou seu nick</code> e depois /configurar."}
	}
	fail, checked := b.storeCodes(ctx, steam, auth, share, 0)
	if fail != "" {
		return Out{Text: fail}
	}
	return Out{Text: "✅ Fechado, <b>" + esc(v.ByID[steam].Name) + "</b>. " + codesOK(checked) + "\n\nA partir da próxima partida, o gravador pega a demo sozinho. Uns 10 minutos depois que ela acaba, o seu melhor lance sai no canal da BNF e no site. Pra acompanhar: /fila"}
}

// dcGravar é o /gravar do Discord.
func (b *Bot) dcGravar(u *User, code string, v *stats.View) Out {
	if b.Board == nil {
		return Out{Text: "O gravador de clipes ainda não está ligado."}
	}
	steam := b.linkedSteam(u, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		return Out{Text: "Primeiro preciso saber quem você é na matilha: manda <code>/eusou seu nick</code>."}
	}
	if code = shareIn.FindString(code); code == "" {
		return Out{Text: "Manda o código da partida: <code>/gravar CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>. Ele está no link de compartilhar a partida ou na <a href=\"" + steamCodesURL + "\">página da Steam</a>, para a mais recente."}
	}
	return Out{Text: strings.ReplaceAll(b.requestText(steam, code), "o clipe chega aqui", "o clipe sai no canal")}
}

// --- Cheater ---

// dcCheater é o /cheater do Discord: a lista com os botões, ou a confirmação de uma partida.
func (b *Bot) dcCheater(u *User, arg string) Out {
	if b.Marks == nil {
		return Out{Text: "As marcas de cheater estão desligadas agora."}
	}
	v := b.currentView()
	if v == nil {
		return Out{Text: loadingText}
	}
	if b.markerFor(v, u) == nil {
		return Out{Text: refuseText}
	}
	if arg = strings.TrimSpace(arg); arg != "" {
		// Aceita o link da partida no site também.
		if i := strings.LastIndexByte(strings.TrimRight(arg, "/"), '/'); i >= 0 {
			arg = strings.TrimRight(arg, "/")[i+1:]
		}
		return b.cheaterAsk(u, arg)
	}
	return b.cheaterList(v)
}

// --- Envio de clipe ---

// dcUploadMax é o maior vídeo que o /enviar do Discord aceita (o mesmo do formulário do site).
const dcUploadMax = 90 << 20

// dcEnviar é o /enviar do Discord: vídeo anexado ou link, com título.
func (b *Bot) dcEnviar(ctx context.Context, u *User, link, title string, att *discordgo.MessageAttachment, v *stats.View) Out {
	if b.Subs == nil {
		return Out{Text: "O envio de clipe está desligado agora."}
	}
	if u == nil {
		return Out{}
	}
	c := subs.Clip{SteamID: b.linkedSteam(u, v), Title: strings.TrimSpace(title), By: u.ID, ByName: u.FirstName}
	var body io.Reader
	var limit int64
	switch {
	case att != nil:
		if att.Size > dcUploadMax {
			return Out{Text: "Esse vídeo passa de 90 MB, que é o máximo do site."}
		}
		dctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		req, err := http.NewRequestWithContext(dctx, http.MethodGet, att.URL, nil)
		if err != nil {
			return Out{Text: "Não consegui baixar o vídeo do Discord."}
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			if err == nil {
				res.Body.Close()
			}
			b.Log.Warn("discord: download do anexo falhou", "err", err)
			return Out{Text: "Não consegui baixar o vídeo do Discord. Tenta de novo daqui a pouco."}
		}
		defer res.Body.Close()
		body, limit = res.Body, dcUploadMax
	case strings.TrimSpace(link) != "":
		l, rest, ok := subs.FindLink(link)
		if !ok {
			return Out{Text: "Não aceito esse link. Vale " + subs.LinkHosts() + "."}
		}
		for _, old := range b.Subs.List() {
			if old.Link == l {
				return Out{Text: "Esse link já está no site: " + b.Site + "/clips#c-" + old.ID}
			}
		}
		c.Link, c.Title = l, cmp.Or(c.Title, strings.TrimSpace(rest))
	default:
		return Out{Text: "<b>Pra mandar um clipe pro site</b>\n• <b>Vídeo:</b> /enviar e anexa o arquivo no campo <i>video</i> (até 90 MB).\n• <b>Link:</b> /enviar com o link do " + esc(subs.LinkHosts()) + " no campo <i>link</i>.\nO título é opcional. Ele aparece em " + b.Site + "/clips na hora."}
	}
	saved, err := b.Subs.Add(c, body, limit, time.Now())
	if err != nil {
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
			b.Log.Warn("discord: não consegui guardar o clipe", "err", err)
		}
		return Out{Text: msg}
	}
	if b.OnSubs != nil {
		b.OnSubs()
	}
	o := Out{Text: "🎬 Clipe no site: <b>" + esc(cmp.Or(saved.Title, "sem título")) + "</b>", KB: Keyboard{{{Text: "Ver no site", URL: b.Site + "/clips#c-" + saved.ID}}}}
	if saved.Video() {
		o.Video = b.Site + saved.Path()
	}
	if saved.SteamID == "" {
		o.Text += "\nDica: manda /eusou seunick e os próximos já saem no seu nome."
	}
	return o
}

// --- Canais e mensagens ---

func (b *Bot) dcConn() *discordConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dc
}

// dcForget muda o estado do Discord e grava.
func (b *Bot) dcForget(fn func(ds *DiscordState)) {
	b.mu.Lock()
	fn(b.discordState())
	b.saveState()
	b.mu.Unlock()
}

// discordChannels são os canais que recebem os avisos: o do /canal e os do /assinar.
func (b *Bot) discordChannels() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	ds := b.state.Discord
	if ds == nil {
		return nil
	}
	var out []string
	for _, ch := range append([]string{ds.Channel}, ds.Subs...) {
		if ch != "" && !slices.Contains(out, ch) {
			out = append(out, ch)
		}
	}
	return out
}

// dcSubscribe liga (ou desliga) os avisos num canal.
func (b *Bot) dcSubscribe(channel string, on bool) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	ds := b.discordState()
	ds.Subs = slices.DeleteFunc(ds.Subs, func(c string) bool { return c == channel })
	if on {
		ds.Subs = append(ds.Subs, channel)
		b.saveState()
		return "Pronto. Os avisos da matilha e os clipes gravados pela BNF também saem neste canal. Pra parar: /parar"
	}
	if ds.Channel == channel {
		ds.Channel = ""
	}
	b.saveState()
	return "Beleza, parei os avisos neste canal. Os comandos continuam funcionando."
}

// dcEdit troca a mensagem guardada pela nova.
func dcEdit(ctx context.Context, s *discordgo.Session, ref DiscordMsg, m *discordgo.MessageSend) error {
	embeds, comps := m.Embeds, m.Components
	if embeds == nil {
		embeds = []*discordgo.MessageEmbed{}
	}
	if comps == nil {
		comps = []discordgo.MessageComponent{}
	}
	_, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{ID: ref.Msg, Channel: ref.Channel, Content: &m.Content,
		Embeds: &embeds, Components: &comps, AllowedMentions: m.AllowedMentions}, discordgo.WithContext(ctx))
	return err
}

// dcGone diz se a mensagem ou o canal sumiu.
func dcGone(err error) bool {
	var re *discordgo.RESTError
	return errors.As(err, &re) && re.Response != nil && re.Response.StatusCode == http.StatusNotFound
}
