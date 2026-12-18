package bot

import (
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
)

// O Discord é a segunda casa da bot: os comandos com / respondem com os mesmos textos do
// Telegram (b.Answer), os botões navegam do mesmo jeito, e os clipes e avisos do grupo saem
// também num canal escolhido com /canal. O vídeo vai como link da página do clipe no site,
// que o Discord mostra com player: o upload de bot tem limite de poucos MB.

const discordColor = 0xff8a2a

// discordCommands são os comandos com / do Discord.
var discordCommands = []*discordgo.ApplicationCommand{
	{Name: "menu", Description: "Menu com botões"},
	{Name: "clips", Description: "Passar os clipes da matilha", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "nome", Description: "Só os clipes dessa pessoa"}}},
	{Name: "clip", Description: "O clip da semana"},
	{Name: "top", Description: "Top 5 da Nota do Grupo"},
	{Name: "rank", Description: "Um rank: aim, premier, flash_friend...", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "rank", Description: "Qual rank (vazio mostra a lista)"}}},
	{Name: "jogador", Description: "Ficha de alguém da matilha", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "nome", Description: "Nick", Required: true}}},
	{Name: "partidas", Description: "Últimas partidas da matilha"},
	{Name: "mapas", Description: "Onde a matilha ganha e onde apanha"},
	{Name: "dupla", Description: "As duplas que mais ganham juntas"},
	{Name: "fato", Description: "Um fun fact da matilha"},
	{Name: "fila", Description: "Seus clipes automáticos: fila e últimos clipes"},
	{Name: "eusou", Description: "Dizer quem você é na matilha", Options: []*discordgo.ApplicationCommandOption{
		{Type: discordgo.ApplicationCommandOptionString, Name: "nick", Description: "Seu nick na matilha", Required: true}}},
	{Name: "canal", Description: "Mandar os clipes e os avisos da matilha neste canal",
		DefaultMemberPermissions: ptr(int64(discordgo.PermissionManageGuild))},
	{Name: "ajuda", Description: "O que eu sei fazer"},
}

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
	b.mu.Unlock()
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
	user := ""
	if i.Member != nil && i.Member.User != nil {
		user = i.Member.User.ID
	} else if i.User != nil {
		user = i.User.ID
	}
	var o Out
	kind := discordgo.InteractionResponseChannelMessageWithSource
	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		d := i.ApplicationCommandData()
		arg := ""
		for _, opt := range d.Options {
			if opt.Type == discordgo.ApplicationCommandOptionString {
				arg = strings.TrimSpace(opt.StringValue())
			}
		}
		o = b.discordCommand(d.Name, arg, user, i.ChannelID, v)
	case discordgo.InteractionMessageComponent:
		o = b.discordButton(i.MessageComponentData().CustomID, v)
		kind = discordgo.InteractionResponseUpdateMessage
	default:
		return
	}
	if o.Text == "" && o.Video == "" {
		o.Text = "Não entendi esse."
	}
	msg := b.discordMessage(o)
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{Type: kind, Data: &discordgo.InteractionResponseData{
		Content: msg.Content, Embeds: msg.Embeds, Components: msg.Components, AllowedMentions: msg.AllowedMentions,
	}}, discordgo.WithContext(ctx))
	if err != nil {
		b.Log.Warn("discord: resposta falhou", "err", err)
	}
}

// discordCommand responde um comando com /.
func (b *Bot) discordCommand(cmd, arg, user, channel string, v *stats.View) Out {
	switch cmd {
	case "ajuda":
		return Out{Text: b.discordHelp(), KB: b.discordMenuKB()}
	case "menu":
		return Out{Text: menuText(), Photo: b.Site + "/s/og.png?v=azul", KB: b.discordMenuKB()}
	case "canal":
		b.mu.Lock()
		b.discordState().Channel = channel
		b.saveState()
		b.mu.Unlock()
		return Out{Text: "Pronto. Os clipes gravados pela BNF e os avisos da matilha vão sair neste canal."}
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
		ds.Links[user] = p.ID
		b.saveState()
		b.mu.Unlock()
		return Out{Text: "Fechou, aqui no Discord você é <b>" + esc(p.Name) + "</b>. Agora o /fila mostra os seus clipes."}
	case "fila":
		if b.Board == nil {
			return Out{Text: "O gravador da BNF não está ligado aqui."}
		}
		b.mu.Lock()
		steam := b.discordState().Links[user]
		b.mu.Unlock()
		text := b.queueText(steam, v, time.Now())
		if steam == "" {
			text += "\n\nPra ver os seus clipes, manda /eusou com o seu nick."
		}
		return Out{Text: text}
	}
	return b.Answer(cmd, arg, Chat{}, v)
}

// discordButton responde o clique num botão: o mesmo dado dos botões do Telegram.
func (b *Bot) discordButton(data string, v *stats.View) Out {
	kind, arg, _ := strings.Cut(data, ":")
	switch kind {
	case "c":
		switch arg {
		case "menu":
			return b.discordCommand("menu", "", "", "", v)
		case "clips":
			return b.discordCommand("clips", "", "", "", v)
		case "ranks":
			return b.Answer("rank", "", Chat{}, v)
		}
		return b.Answer(arg, "", Chat{}, v)
	case "r":
		return b.Answer("rank", arg, Chat{}, v)
	case "p":
		return b.Answer("jogador", arg, Chat{}, v)
	case "n":
		return b.browseCallback(arg, v)
	}
	return Out{}
}

// discordButtonOK diz se o botão funciona no Discord (os de mix, envio e votação ainda não).
func discordButtonOK(data string) bool {
	kind, arg, _ := strings.Cut(data, ":")
	switch kind {
	case "r", "p", "n":
		return true
	case "c":
		return slices.Contains([]string{"menu", "clips", "clip", "top", "ranks", "partidas", "mapas", "dupla", "fato", "ajuda"}, arg)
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
	sb.WriteString("<b>Bad News Furs Bot</b>, o bot da matilha. Números do Leetify.\n\n")
	for _, c := range discordCommands {
		fmt.Fprintf(&sb, "/%s · %s\n", c.Name, esc(c.Description))
	}
	sb.WriteString("\nOs clipes gravados pela BNF e os avisos saem no canal escolhido com /canal. Site: " + b.Site)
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
		e := &discordgo.MessageEmbed{Description: cut(text, 4000), Color: discordColor}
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
		case "code", "pre":
			sb.WriteString("`")
			code = !closing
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

// DiscordPost manda no canal do Discord (o escolhido com /canal). Sem conexão ou sem canal,
// não faz nada.
func (b *Bot) DiscordPost(ctx context.Context, o Out) {
	b.mu.Lock()
	dc := b.dc
	ch := ""
	if b.state.Discord != nil {
		ch = b.state.Discord.Channel
	}
	b.mu.Unlock()
	if dc == nil || ch == "" {
		return
	}
	if _, err := dc.s.ChannelMessageSendComplex(ch, b.discordMessage(o), discordgo.WithContext(ctx)); err != nil {
		b.Log.Warn("discord: aviso não saiu", "err", err)
	}
}

// DiscordClip posta no canal do Discord o clipe que o gravador da BNF acabou de mandar, com a
// jogada da partida e o MVP da matilha quando for o caso.
func (b *Bot) DiscordClip(ctx context.Context, c subs.Clip) {
	if !c.Video() {
		return
	}
	lines := b.featureLines(c)
	if len(lines) == 0 {
		lines = []string{"🎬 <b>" + esc(b.clipWho(c)) + "</b> · " + esc(c.Title)}
	}
	text := strings.Join(lines, "\n\n")
	if c.Map != "" {
		text += "\n\n🗺️ " + esc(c.Map)
		if !c.PlayedAt.IsZero() {
			text += " · " + c.PlayedAt.In(brt).Format("02/01 15:04")
		}
	}
	text += "\n<i>Gravado pela BNF, direto pelo nosso bot oficial (beta)</i>"
	b.DiscordPost(ctx, Out{Text: text, Video: b.Site + c.Path()})
}
