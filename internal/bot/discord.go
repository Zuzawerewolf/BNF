package bot

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// O Discord é a segunda casa da bot: os comandos com / respondem com os mesmos textos do
// Telegram (b.Answer), os botões navegam do mesmo jeito, e os clipes e avisos do grupo saem
// também no canal escolhido com /canal (e nos do /assinar). O vídeo vai anexado, que é o que
// o Discord toca (dcvideo.go); a fase 2 (mix, Overwatch, envio...) fica em discord2.go.

const discordColor = 0xff8a2a

// discordCommands são os comandos com / do Discord.
var discordCommands = []*discordgo.ApplicationCommand{
	{Name: "menu", Description: "Menu com botões"},
	{Name: "clips", Description: "Passar os clipes da matilha", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "nome", Description: "Só os clipes dessa pessoa"}}},
	{Name: "clip", Description: "O clip da semana"},
	{Name: "enviar", Description: "Mandar um clipe pro site (vídeo ou link)", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionAttachment, Name: "video", Description: "O vídeo (até 90 MB)"},
		{Type: discordgo.ApplicationCommandOptionString, Name: "link", Description: "Ou o link do clipe"},
		{Type: discordgo.ApplicationCommandOptionString, Name: "titulo", Description: "Título do clipe"}}},
	{Name: "mix", Description: "Marcar um mix: hoje 22h mirage", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "texto", Description: "Quando e onde (vazio mostra o mix aberto); add/tira nome"}}},
	{Name: "placar", Description: "Placar do jogo do mix: 13 9", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "placar", Description: "13 9, ou o nome do time que ganhou", Required: true}}},
	{Name: "top", Description: "Top 5 da Nota do Grupo"},
	{Name: "rank", Description: "Um rank: aim, premier, flash_friend...", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "rank", Description: "Qual rank (vazio mostra a lista)"}}},
	{Name: "jogador", Description: "Ficha de alguém da matilha", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "nome", Description: "Nick", Required: true}}},
	{Name: "partidas", Description: "Últimas partidas da matilha"},
	{Name: "lances", Description: "Escolher um lance das últimas partidas e pedir o clipe"},
	{Name: "mapas", Description: "Onde a matilha ganha e onde apanha"},
	{Name: "dupla", Description: "As duplas que mais ganham juntas"},
	{Name: "fato", Description: "Um fun fact da matilha"},
	{Name: "eusou", Description: "Dizer quem você é na matilha", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "nick", Description: "Seu nick na matilha", Required: true}}},
	{Name: "configurar", Description: "Ligar os clipes automáticos das suas partidas"},
	{Name: "fila", Description: "Seus clipes automáticos: fila e últimos clipes"},
	{Name: "gravar", Description: "Pedir o clipe de uma partida", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "codigo", Description: "CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx", Required: true}}},
	{Name: "overwatch", Description: "Mandar a demo de um suspeito pra matilha julgar"},
	{Name: "cheater", Description: "Só da matilha: lista e desmarca partidas com cheater", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "partida", Description: "Id ou link da partida para marcar"}}},
	{Name: "canal", Description: "Mandar os clipes, o mix e os avisos da matilha neste canal",
		DefaultMemberPermissions: ptr(int64(discordgo.PermissionManageGuild))},
	{Name: "assinar", Description: "Receber os avisos da matilha também neste canal",
		DefaultMemberPermissions: ptr(int64(discordgo.PermissionManageGuild))},
	{Name: "parar", Description: "Parar os avisos neste canal",
		DefaultMemberPermissions: ptr(int64(discordgo.PermissionManageGuild))},
	{Name: "ajuda", Description: "O que eu sei fazer"},
}

// dcEphemeral são os comandos que respondem só para quem pediu.
var dcEphemeral = map[string]bool{"eusou": true, "fila": true, "canal": true, "assinar": true, "parar": true,
	"configurar": true, "gravar": true, "overwatch": true, "cheater": true, "mix": true, "placar": true}

func ptr[T any](v T) *T { return &v }

// discordConn é a conexão com o Discord.
type discordConn struct {
	s *discordgo.Session
}

// RunDiscord conecta a bot no Discord e fica até o ctx acabar. Sem token, confere a cada
// minuto se o arquivo dele apareceu, para ligar sem reiniciar o site.
func (b *Bot) RunDiscord(ctx context.Context) {
	tokenFile := b.DiscordTokenFile
	token := strings.TrimSpace(os.Getenv("DISCORD_BOT_TOKEN"))
	for token == "" {
		if raw, err := os.ReadFile(tokenFile); err == nil {
			token = strings.TrimSpace(string(raw))
		}
		if token != "" {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		b.Log.Warn("discord: token inválido", "err", err)
		return
	}
	s.Identify.Intents = discordgo.IntentsGuilds
	s.AddHandler(func(s *discordgo.Session, g *discordgo.GuildCreate) {
		if _, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, g.ID, discordCommands); err != nil {
			b.Log.Warn("discord: não registrei os comandos", "servidor", g.Name, "err", err)
			return
		}
		b.Log.Info("discord: comandos no servidor", "servidor", g.Name)
	})
	s.AddHandler(func(s *discordgo.Session, i *discordgo.InteractionCreate) {
		b.discordInteraction(ctx, s, i)
	})
	if err := s.Open(); err != nil {
		b.Log.Warn("discord: não conectei", "err", err)
		return
	}
	b.Log.Info("discord: conectada", "bot", s.State.User.Username)
	b.mu.Lock()
	b.dc = &discordConn{s: s}
	b.dcCtx = ctx
	b.mu.Unlock()
	go func() {
		b.discordAvatar(ctx, s)
		b.discordBackfill(ctx)
		b.discordWarm(ctx, b.dcRecentVideos(10), b.discordLimit("", b.dcMainChannel()))
	}()
	<-ctx.Done()
	b.mu.Lock()
	b.dc = nil
	b.mu.Unlock()
	s.Close()
}

func (b *Bot) discordInteraction(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate) {
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	u := dcFrom(i)
	if u == nil {
		return
	}
	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		d := i.ApplicationCommandData()
		args := map[string]string{}
		var att *discordgo.MessageAttachment
		for _, opt := range d.Options {
			switch opt.Type {
			case discordgo.ApplicationCommandOptionString:
				args[opt.Name] = strings.TrimSpace(opt.StringValue())
			case discordgo.ApplicationCommandOptionAttachment:
				if id, ok := opt.Value.(string); ok && d.Resolved != nil {
					att = d.Resolved.Attachments[id]
				}
			}
		}
		// Responde "pensando" na hora: o vídeo pode levar uns segundos para ficar pronto.
		b.dcDefer(ctx, s, i, dcEphemeral[d.Name], false)
		b.dcReply(ctx, s, i, b.discordCommand(ctx, i, d.Name, args, att, u, v))
	case discordgo.InteractionMessageComponent:
		data := i.MessageComponentData().CustomID
		if data == "cfg" {
			b.dcCodesModal(ctx, s, i)
			return
		}
		kind, arg, _ := strings.Cut(data, ":")
		switch kind {
		case "m", "ow", "od", "mk", "um", "nx":
			b.dcDefer(ctx, s, i, true, false)
			b.dcReply(ctx, s, i, b.dcAction(ctx, kind, arg, u, v))
			return
		case "L":
			if rest, ok := strings.CutPrefix(arg, "p:"); ok {
				b.dcDefer(ctx, s, i, true, false)
				b.dcReply(ctx, s, i, b.dcLancePick(ctx, i.ChannelID, rest, u, v))
				return
			}
		}
		// Na resposta de um comando, a navegação troca a mensagem no lugar; num post do canal,
		// abre uma resposta só para quem clicou, sem mexer no post de todo mundo.
		inPlace := i.Message != nil && (i.Message.Interaction != nil || i.Message.InteractionMetadata != nil)
		b.dcDefer(ctx, s, i, !inPlace, inPlace)
		b.dcReply(ctx, s, i, b.discordButton(data, v))
	case discordgo.InteractionModalSubmit:
		b.dcDefer(ctx, s, i, true, false)
		b.dcReply(ctx, s, i, b.dcCodesSubmit(ctx, i, u, v))
	}
}

// dcDefer responde na hora que a resposta vem: nova (só para quem pediu, se ephemeral) ou no
// lugar da mensagem do botão (update).
func (b *Bot) dcDefer(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, ephemeral, update bool) {
	r := &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredChannelMessageWithSource}
	switch {
	case update:
		r.Type = discordgo.InteractionResponseDeferredMessageUpdate
	case ephemeral:
		r.Data = &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral}
	}
	if err := s.InteractionRespond(i.Interaction, r, discordgo.WithContext(ctx)); err != nil {
		b.Log.Warn("discord: resposta falhou", "err", err)
	}
}

// dcReply põe a resposta no lugar do "pensando", com o vídeo anexado quando tem.
func (b *Bot) dcReply(ctx context.Context, s *discordgo.Session, i *discordgo.InteractionCreate, o Out) {
	if o.Text == "" && o.Video == "" {
		o.Text = "Não entendi esse."
	}
	msg := b.discordMessage(o)
	embeds, comps := msg.Embeds, msg.Components
	if embeds == nil {
		embeds = []*discordgo.MessageEmbed{}
	}
	if comps == nil {
		comps = []discordgo.MessageComponent{}
	}
	e := &discordgo.WebhookEdit{Content: &msg.Content, Embeds: &embeds, Components: &comps, AllowedMentions: msg.AllowedMentions,
		Attachments: &[]*discordgo.MessageAttachment{}}
	if f, done, ok := b.discordFile(ctx, o.Video, b.discordLimit(i.GuildID, i.ChannelID)); ok {
		defer done()
		e.Files = []*discordgo.File{f}
		empty := ""
		e.Content = &empty
	}
	if _, err := s.InteractionResponseEdit(i.Interaction, e, discordgo.WithContext(ctx)); err != nil {
		b.Log.Warn("discord: resposta falhou", "err", err)
	}
}

// dcAction é o clique nos botões que fazem algo (mix, voto do Overwatch, cheater): a resposta
// sai só para quem clicou, e os cartões se atualizam sozinhos.
func (b *Bot) dcAction(ctx context.Context, kind, arg string, u *User, v *stats.View) Out {
	q := &CallbackQuery{From: u}
	switch kind {
	case "m":
		toast, _ := b.mixClick(ctx, q, arg, v)
		return Out{Text: cmp.Or(toast, "Feito.")}
	case "ow":
		return Out{Text: cmp.Or(b.caseVote(ctx, q, arg), "Não deu para votar agora.")}
	case "od":
		return b.dcCaseDemo(u, arg, v)
	default:
		if b.Marks == nil {
			return Out{Text: "As marcas de cheater estão desligadas agora."}
		}
		return b.cheaterAct(u, kind, arg)
	}
}

// discordCommand responde um comando com /.
func (b *Bot) discordCommand(ctx context.Context, i *discordgo.InteractionCreate, cmd string, args map[string]string, att *discordgo.MessageAttachment, u *User, v *stats.View) Out {
	arg := ""
	for _, k := range []string{"nome", "rank", "nick", "texto", "placar", "codigo", "partida"} {
		arg = cmp.Or(arg, args[k])
	}
	channel := i.ChannelID
	switch cmd {
	case "ajuda":
		return Out{Text: b.discordHelp(), KB: b.discordMenuKB()}
	case "menu":
		return Out{Text: dcMenuText(), Photo: b.Site + "/s/og.png?v=raposa", KB: b.discordMenuKB()}
	case "canal":
		b.mu.Lock()
		b.discordState().Channel = channel
		b.saveState()
		b.mu.Unlock()
		go b.discordBackfill(b.discordCtx())
		return Out{Text: "Pronto. Os clipes gravados pela BNF, o mix e os avisos da matilha vão sair neste canal."}
	case "assinar":
		return Out{Text: b.dcSubscribe(channel, true)}
	case "parar":
		return Out{Text: b.dcSubscribe(channel, false)}
	case "mix":
		return b.discordMixCmd(ctx, channel, arg, u, v)
	case "placar":
		if b.Mixes == nil || b.dcMixChat() == 0 {
			return Out{Text: "Não tem mix ligado aqui."}
		}
		if text := b.placar(ctx, b.dcMixChat(), arg); text != "" {
			return Out{Text: text}
		}
		return Out{Text: "Placar anotado. O cartão do mix já mostra."}
	case "enviar":
		return b.dcEnviar(ctx, u, args["link"], args["titulo"], att, v)
	case "configurar":
		return b.dcConfigurar(u, v)
	case "gravar":
		return b.dcGravar(u, arg, v)
	case "lances":
		return b.lancesList(v)
	case "overwatch":
		return b.dcOverwatch(u, v)
	case "cheater":
		return b.dcCheater(u, arg)
	}
	if v == nil {
		return Out{Text: "Ainda tô buscando os dados no Leetify. Tenta de novo em um minuto."}
	}
	switch cmd {
	case "clips":
		steam := ""
		if arg != "" {
			p := v.FindPlayer(arg)
			if p == nil {
				return Out{Text: "Não achei ninguém da matilha com esse nome."}
			}
			steam = p.ID
		}
		return b.browse(v, steam, 0)
	case "eusou":
		p := v.FindPlayer(arg)
		if p == nil {
			return Out{Text: "Não achei esse nick na matilha. Usa o nome que aparece no site."}
		}
		b.mu.Lock()
		ds := b.discordState()
		if ds.Links == nil {
			ds.Links = map[string]string{}
		}
		ds.Links[dcID(u.ID)] = p.ID
		b.saveState()
		b.mu.Unlock()
		return Out{Text: "Fechou, aqui no Discord você é <b>" + esc(p.Name) + "</b>. Agora o /fila mostra os seus clipes, e o mix e o /configurar já te reconhecem."}
	case "fila":
		if b.Board == nil {
			return Out{Text: "O gravador da BNF não está ligado aqui."}
		}
		steam := b.dcLinked(u.ID)
		text := b.queueText(steam, v, time.Now())
		if steam == "" {
			text += "\n\nPra ver os seus clipes, manda /eusou com o seu nick."
		}
		return Out{Text: text}
	}
	return b.Answer(cmd, arg, Chat{}, v)
}

// discordButton responde o clique num botão de navegação: o mesmo dado dos botões do Telegram.
func (b *Bot) discordButton(data string, v *stats.View) Out {
	kind, arg, _ := strings.Cut(data, ":")
	switch kind {
	case "c":
		switch arg {
		case "menu":
			return Out{Text: dcMenuText(), Photo: b.Site + "/s/og.png?v=raposa", KB: b.discordMenuKB()}
		case "clips":
			if v == nil {
				return Out{Text: loadingText}
			}
			return b.browse(v, "", 0)
		case "ranks":
			return b.Answer("rank", "", Chat{}, v)
		case "mix":
			return Out{Text: mixHelp()}
		}
		return b.Answer(arg, "", Chat{}, v)
	case "r":
		return b.Answer("rank", arg, Chat{}, v)
	case "p":
		return b.Answer("jogador", arg, Chat{}, v)
	case "n":
		return b.browseCallback(arg, v)
	case "L":
		if o, ok := b.lancesNav(arg, v); ok {
			return o
		}
	}
	return Out{}
}

// discordButtonOK diz se o botão funciona no Discord.
func discordButtonOK(data string) bool {
	if data == "cfg" {
		return true
	}
	kind, arg, _ := strings.Cut(data, ":")
	switch kind {
	case "r", "p", "n", "ow", "od", "mk", "um", "nx", "L":
		return true
	case "m":
		return !strings.HasSuffix(arg, ":hr")
	case "c":
		return slices.Contains([]string{"menu", "clips", "clip", "top", "ranks", "partidas", "mapas", "dupla", "fato", "ajuda", "mix"}, arg)
	}
	return false
}

func (b *Bot) discordMenuKB() Keyboard {
	var kb Keyboard
	for _, row := range b.menuKB() {
		var r []Button
		for _, bt := range row {
			if bt.URL != "" || discordButtonOK(bt.Data) {
				r = append(r, bt)
			}
		}
		if len(r) > 0 {
			kb = append(kb, r)
		}
	}
	return kb
}

func (b *Bot) discordHelp() string {
	var sb strings.Builder
	sb.WriteString("<b>Bad News Furs</b>, o bot da matilha. Números do Leetify.\n\n")
	for _, c := range discordCommands {
		fmt.Fprintf(&sb, "/%s · %s\n", c.Name, esc(c.Description))
	}
	sb.WriteString("\nOs clipes gravados pela BNF (com o vídeo aqui mesmo), o mix e os avisos saem no canal escolhido com /canal. O mix é o mesmo do grupo do Telegram: quem entra por lá ou por aqui cai na mesma lista. Site: " + b.Site)
	return sb.String()
}

// discordState devolve o estado do Discord, criando se faltar. Chamar com b.mu.
func (b *Bot) discordState() *DiscordState {
	if b.state.Discord == nil {
		b.state.Discord = &DiscordState{}
	}
	return b.state.Discord
}

// discordMessage converte a mensagem do Telegram: o texto vai num embed (até 4096 letras), a
// foto como imagem dele, o vídeo como link no conteúdo (o Discord põe o player) e os botões que
// funcionam lá.
func (b *Bot) discordMessage(o Out) *discordgo.MessageSend {
	m := &discordgo.MessageSend{AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}}
	video := b.discordVideo(o.Video)
	if text := strings.TrimSpace(discordMarkdown(o.Text)); text != "" {
		e := &discordgo.MessageEmbed{Description: cut(text, 4000), Color: discordColor, Footer: b.discordFooter("Bad News Furs · números do Leetify")}
		if o.Photo != "" && video == "" && strings.HasPrefix(o.Photo, "http") {
			e.Image = &discordgo.MessageEmbedImage{URL: o.Photo}
		}
		m.Embeds = []*discordgo.MessageEmbed{e}
	}
	m.Content = video
	m.Components = discordRows(o.KB)
	return m
}

// discordVideo é o link que vai no conteúdo: a página do clipe para os vídeos do site (com
// player no Discord) ou o próprio link. file_id do Telegram não serve lá.
func (b *Bot) discordVideo(video string) string {
	if !strings.HasPrefix(video, "http") {
		return ""
	}
	if f, ok := strings.CutPrefix(video, b.Site+"/m/"); ok {
		id, _, _ := strings.Cut(f, ".")
		return b.Site + "/clipe/" + id
	}
	return video
}

// discordRows monta os botões: até 5 por linha e 5 linhas; dado que o Discord não trata sai.
func discordRows(kb Keyboard) []discordgo.MessageComponent {
	var rows [][]discordgo.MessageComponent
	var all []discordgo.MessageComponent
	for _, row := range kb {
		var r []discordgo.MessageComponent
		for _, bt := range row {
			label := cut(bt.Text, 80)
			switch {
			case bt.URL != "":
				r = append(r, discordgo.Button{Label: label, Style: discordgo.LinkButton, URL: bt.URL})
			case discordButtonOK(bt.Data) && len(bt.Data) <= 100:
				r = append(r, discordgo.Button{Label: label, Style: discordgo.SecondaryButton, CustomID: bt.Data})
			}
		}
		for len(r) > 5 {
			rows, r = append(rows, r[:5]), r[5:]
		}
		if len(r) > 0 {
			rows = append(rows, r)
		}
		all = append(all, r...)
	}
	if len(rows) > 5 {
		// Muitas linhas curtas (a lista de ranks): junta de 5 em 5, até 25 botões.
		rows = nil
		for len(all) > 0 && len(rows) < 5 {
			n := min(5, len(all))
			rows, all = append(rows, all[:n]), all[n:]
		}
	}
	out := make([]discordgo.MessageComponent, 0, len(rows))
	for _, r := range rows {
		out = append(out, discordgo.ActionsRow{Components: r})
	}
	return out
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

var (
	reTag  = regexp.MustCompile(`(?s)<(/?)([a-z]+)([^>]*)>`)
	reHref = regexp.MustCompile(`href="([^"]*)"`)
	mdEsc  = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, `~`, `\~`, "`", "\\`", `|`, `\|`)
)

// discordMarkdown troca o HTML do Telegram pelo Markdown do Discord. Link para usuário do
// Telegram (tg://) vira só o nome.
func discordMarkdown(s string) string {
	var sb strings.Builder
	var href []string
	code := false
	last := 0
	text := func(t string) {
		t = html.UnescapeString(t)
		if !code {
			t = mdEsc.Replace(t)
		}
		sb.WriteString(t)
	}
	for _, m := range reTag.FindAllStringSubmatchIndex(s, -1) {
		text(s[last:m[0]])
		last = m[1]
		closing, tag, attrs := s[m[2]:m[3]] == "/", s[m[4]:m[5]], s[m[6]:m[7]]
		switch tag {
		case "b", "strong":
			sb.WriteString("**")
		case "i", "em":
			sb.WriteString("*")
		case "u", "ins":
			sb.WriteString("__")
		case "s", "del", "strike":
			sb.WriteString("~~")
		case "pre":
			if closing {
				sb.WriteString("\n```")
			} else {
				sb.WriteString("```\n")
			}
			code = !closing
		case "code":
			if !code || closing {
				sb.WriteString("`")
				code = !closing
			}
		case "tg", "span", "blockquote":
			// spoiler e citação: fica o texto
		case "a":
			if !closing {
				u := ""
				if h := reHref.FindStringSubmatch(attrs); h != nil {
					u = html.UnescapeString(h[1])
				}
				if strings.HasPrefix(u, "http") {
					sb.WriteString("[")
					href = append(href, u)
				} else {
					href = append(href, "")
				}
			} else if n := len(href); n > 0 {
				if u := href[n-1]; u != "" {
					sb.WriteString("](" + u + ")")
				}
				href = href[:n-1]
			}
		}
	}
	text(s[last:])
	return sb.String()
}

// DiscordPost manda nos canais do Discord (o do /canal e os do /assinar). Com vídeo, roda à
// parte: a cópia que cabe no Discord pode levar uns segundos, e o Telegram não espera.
func (b *Bot) DiscordPost(ctx context.Context, o Out) {
	if b.dcConn() == nil {
		return
	}
	if strings.HasPrefix(o.Video, "http") {
		go b.discordSendAll(context.WithoutCancel(ctx), b.discordMessage(o), o.Video)
		return
	}
	b.discordSendAll(ctx, b.discordMessage(o), "")
}

// DiscordClip posta no canal do Discord o clipe que o gravador da BNF acabou de mandar, com a
// jogada da partida e o MVP da matilha quando for o caso.
func (b *Bot) DiscordClip(ctx context.Context, c subs.Clip) {
	if !c.Video() || b.dcConn() == nil {
		return
	}
	go b.discordSendAll(context.WithoutCancel(ctx), b.discordClipMessage(c), b.Site+c.Path())
}

// discordClipMessage é o cartão do clipe no jeito do Discord: quem fez (nome, foto e link da
// ficha), o lance como título clicável, os destaques, o mapa e a data, e o link da página do
// clipe no conteúdo, que o Discord mostra com player.
func (b *Bot) discordClipMessage(c subs.Clip) *discordgo.MessageSend {
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	page := b.Site + "/clipe/" + c.ID
	e := &discordgo.MessageEmbed{Title: cut(cmp.Or(c.Title, "Clipe da matilha"), 256), URL: page, Color: discordColor,
		Footer: b.discordFooter("Gravado pela BNF, direto pelo nosso bot oficial · beta")}
	author := &discordgo.MessageEmbedAuthor{Name: b.clipWho(c)}
	var p *stats.Player
	if v != nil {
		p = v.ByID[c.SteamID]
	}
	if p != nil {
		author.IconURL, author.URL = p.AvatarFull, b.Site+"/player/"+p.ID
	}
	e.Author = author
	if lines := b.featureLines(c); len(lines) > 0 {
		e.Description = cut(discordMarkdown(strings.Join(lines, "\n\n")), 4000)
	}
	if c.Map != "" {
		e.Fields = append(e.Fields, &discordgo.MessageEmbedField{Name: "Mapa", Value: web.MapName(c.Map), Inline: true})
	}
	at := c.CreatedAt
	if !c.PlayedAt.IsZero() {
		at = c.PlayedAt
		e.Fields = append(e.Fields, &discordgo.MessageEmbedField{Name: "Partida", Value: at.In(brt).Format("02/01 15:04"), Inline: true})
	}
	if !at.IsZero() {
		e.Timestamp = at.UTC().Format(time.RFC3339)
	}
	kb := Keyboard{{{Text: "Ver no site", URL: page}}}
	if p != nil {
		kb[0] = append(kb[0], Button{Text: "Ficha de " + clipName(v, p.ID), Data: "p:" + p.ID})
	}
	kb[0] = append(kb[0], Button{Text: "Mais clipes", Data: "c:clips"})
	kb = append(kb, b.clipKB(c)...)
	return &discordgo.MessageSend{Content: page, Embeds: []*discordgo.MessageEmbed{e}, Components: discordRows(kb),
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}}
}

func (b *Bot) discordFooter(text string) *discordgo.MessageEmbedFooter {
	return &discordgo.MessageEmbedFooter{Text: text, IconURL: b.Site + "/s/icon-192.png?v=raposa"}
}

// discordSendAll manda a mensagem em todos os canais de aviso, com o vídeo anexado.
func (b *Bot) discordSendAll(ctx context.Context, m *discordgo.MessageSend, video string) {
	for _, ch := range b.discordChannels() {
		b.discordSendTo(ctx, ch, m, video)
	}
}

// discordSendTo manda num canal. Com vídeo, anexa o arquivo (que é o que o Discord toca) e tira
// o link do conteúdo; se não der, fica o link.
func (b *Bot) discordSendTo(ctx context.Context, ch string, m *discordgo.MessageSend, video string) bool {
	dc := b.dcConn()
	if dc == nil || ch == "" {
		return false
	}
	send := *m
	if f, done, ok := b.discordFile(ctx, video, b.discordLimit("", ch)); ok {
		defer done()
		send.Files = []*discordgo.File{f}
		send.Content = ""
	}
	if _, err := dc.s.ChannelMessageSendComplex(ch, &send, discordgo.WithContext(ctx)); err != nil {
		b.Log.Warn("discord: mensagem não saiu", "err", err)
		return false
	}
	return true
}

// dcMainChannel é o canal do /canal.
func (b *Bot) dcMainChannel() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state.Discord == nil {
		return ""
	}
	return b.state.Discord.Channel
}

// dcRecentVideos são os vídeos dos últimos n clipes do gravador, do mais velho para o mais novo.
func (b *Bot) dcRecentVideos(n int) []string {
	var out []string
	for _, c := range b.dcRecentClips(n) {
		out = append(out, b.Site+c.Path())
	}
	return out
}

func (b *Bot) dcRecentClips(n int) []subs.Clip {
	if b.Subs == nil {
		return nil
	}
	var auto []subs.Clip
	for _, c := range b.Subs.List() {
		if c.Auto() && c.Video() {
			auto = append(auto, c)
		}
	}
	slices.SortFunc(auto, func(x, y subs.Clip) int { return x.CreatedAt.Compare(y.CreatedAt) })
	return auto[max(0, len(auto)-n):]
}

// discordCtx é o contexto da conexão com o Discord (para o que roda depois de um comando).
func (b *Bot) discordCtx() context.Context {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.dcCtx != nil {
		return b.dcCtx
	}
	return context.Background()
}

// backfillClips é quantos clipes do gravador a leva de estreia do canal reposta.
const backfillClips = 5

// backfillVersion sobe quando a estreia muda e vale mandar de novo (2: os vídeos anexados).
const backfillVersion = 2

// discordBackfill manda a estreia no canal, uma vez por versão: as boas-vindas com o menu, os
// últimos clipes gravados pela BNF (do mais velho para o mais novo) e o clip da semana.
func (b *Bot) discordBackfill(ctx context.Context) {
	b.mu.Lock()
	ds := b.state.Discord
	ready := b.dc != nil && ds != nil && ds.Channel != "" && ds.BackfillV < backfillVersion
	again, ch := false, ""
	if ready {
		again, ch = ds.Backfill, ds.Channel
		ds.Backfill, ds.BackfillV = true, backfillVersion
		b.saveState()
	}
	v := b.view
	b.mu.Unlock()
	if !ready {
		return
	}
	b.Log.Info("discord: mandando a estreia no canal")
	hello := "<b>A Bad News Furs chegou no Discord</b>\nOs clipes gravados pela BNF, a jogada da partida, o MVP da matilha, o clip da semana, o mix e os avisos da matilha saem aqui, como no Telegram. Os comandos com / funcionam em qualquer canal: começa pelo /menu.\n\nOs últimos clipes do gravador:"
	if again {
		hello = "<b>Agora com os vídeos aqui mesmo</b>\nOs clipes gravados pela BNF saem com o vídeo no Discord, e chegaram o /mix (o mesmo lobby do grupo do Telegram), o /placar, o /enviar, o /configurar, o /gravar, o /overwatch e o /cheater. Tudo no /ajuda.\n\nOs últimos clipes do gravador, de novo, agora com o vídeo:"
	}
	b.discordSendTo(ctx, ch, b.discordMessage(Out{Text: hello, KB: b.discordMenuKB()}), "")
	for _, c := range b.dcRecentClips(backfillClips) {
		if ctx.Err() != nil {
			return
		}
		b.discordSendTo(ctx, ch, b.discordClipMessage(c), b.Site+c.Path())
	}
	if v != nil && v.Week != nil && v.Week.Clip.ID != "" {
		o := b.Answer("clip", "", Chat{}, v)
		b.discordSendTo(ctx, ch, b.discordMessage(o), o.Video)
	}
}
