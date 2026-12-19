package bot

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/friends"
	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/overwatch"
	"github.com/Zuzawerewolf/BNF/internal/party"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/steam"
	"github.com/Zuzawerewolf/BNF/internal/store"
	"github.com/Zuzawerewolf/BNF/internal/subs"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

const maxEventsPerMessage = 6

type Bot struct {
	TG *Telegram
	// dc é a conexão com o Discord (RunDiscord), com b.mu.
	dc    *discordConn
	dcCtx context.Context
	// dcEnc deixa um ffmpeg por vez; dcMixMu, um cartão de mix por vez no Discord.
	dcEnc   sync.Mutex
	dcMixMu sync.Mutex
	// DiscordCacheDir guarda as cópias dos vídeos que cabem no limite de anexo do Discord.
	DiscordCacheDir string
	// DiscordTokenFile é onde fica o token do bot do Discord, se não vier em DISCORD_BOT_TOKEN.
	DiscordTokenFile string
	StatePath        string
	// AvisoPath é o aviso.json. Vazio usa o mesmo diretório do estado.
	AvisoPath string
	Site      string
	Log       *slog.Logger
	// Subs guarda os clipes mandados à mão. Sem ele o envio fica desligado.
	Subs *subs.Store
	// Board é o quadro do gravador: a fila e os pedidos de partida (/fila, /gravar).
	Board *clipper.Board
	// OnSubs é chamado quando um clipe manual entra, muda ou sai, para o site se refazer.
	OnSubs func()
	// Admins podem mexer em qualquer clipe e trocar vínculos do /eusou.
	Admins map[int64]bool
	// Mixes guarda os mixes marcados no grupo. Sem ele o /mix fica desligado.
	Mixes *mix.Store
	// QuietFrom e QuietTo são as horas (Brasília) em que o tópico geral não recebe
	// aviso automático. Iguais, não há silêncio.
	QuietFrom, QuietTo int
	// OnMix é chamado quando um mix muda, para o site se refazer.
	OnMix func()
	// TGPhotoDir guarda a foto do Telegram de quem entra no mix sem Steam ligada.
	TGPhotoDir string
	photoBusy  sync.Map
	// hourAsk é quando cada chat pediu o Sugerir horário pela última vez (mixtime.go).
	hourAsk sync.Map

	username string
	// setups são os /configurar em andamento, por id do Telegram (travado por mu).
	setups map[int64]setup
	mu     sync.Mutex
	// mixMu serializa a edição do cartão do mix com a expiração: um clique que grava logo antes
	// de o lobby vencer não pode pôr o cartão com botões por cima do "Mix expirado".
	mixMu    sync.Mutex
	state    *State
	view     *stats.View
	clipHits map[int64][]time.Time
	clipAsk  map[int64]map[string]*clipGate
	clipTok  map[string]*clipGate
	clipSeq  uint64
	markHits map[int64][]time.Time
	members  map[int64]memberCache
	lastSub  map[int64]lastSub
	links    atomic.Pointer[map[string]string]
	atos     atomic.Pointer[map[string]ato]

	// Joined guarda quem entrou pelo /matilha; sem ele o comando fica desligado. Base é a lista
	// do friends.json, para não repetir ninguém. Steam resolve o link de apelido e lê o nick.
	// OnJoin é chamado quando alguém entra ou sai, para o site buscar a lista nova.
	// Codes são os códigos de partida do gravador de clipes (/demos); sem ele o comando avisa
	// que o gravador não está ligado.
	Codes *clipper.Codes

	Joined   *friends.Joined
	Base     []friends.Friend
	Steam    *steam.Client
	OnJoin   func()
	joinHits map[int64][]time.Time

	// Marks guarda as partidas marcadas como "tinha cheater"; sem ele a bot não aceita marcação.
	// OnMarks é chamado depois de marcar ou desmarcar, para o site remontar a view e a nota.
	Marks   *store.Marks
	OnMarks func()

	// Cases são os casos do Overwatch; sem ele o /overwatch fica desligado. OnCases é chamado
	// quando um caso muda (voto, fechamento), para o site se refazer.
	Cases   *overwatch.Store
	OnCases func()
	owNudge chan struct{}

	// lastFact é o último fun fact mandado, para o próximo ser outro.
	lastFact string
	// PartyGap é a espera entre avisos de partida. Em produção são 3 minutos. Zero não espera.
	PartyGap  time.Duration
	lastParty time.Time
}

// Init carrega o estado salvo; chamar antes de Run e OnView.
func (b *Bot) Init() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.loadState()
	b.owNudge = make(chan struct{}, 1)
	b.syncLinks()
	b.syncAtos()
}

func (b *Bot) loadState() {
	b.state = NewState()
	raw, err := os.ReadFile(b.StatePath)
	if err != nil {
		return
	}
	if err := json.Unmarshal(raw, b.state); err != nil {
		b.Log.Error("estado do bot ilegível, começando do zero", "err", err)
		b.state = NewState()
		return
	}
	if b.state.Chats == nil {
		b.state.Chats = map[int64]string{}
	}
	if b.state.Leaders == nil {
		b.state.Leaders = map[string]string{}
	}
	if b.state.Premier == nil {
		b.state.Premier = map[string]int{}
	}
	if b.state.Announced == nil {
		b.state.Announced = map[string]int64{}
	}
	if b.state.Links == nil {
		b.state.Links = map[string]string{}
	}
	if b.state.Atos == nil {
		b.state.Atos = map[string]ato{}
	}
}

// saveState precisa ser chamado com b.mu travado.
func (b *Bot) saveState() {
	raw, err := json.Marshal(b.state)
	if err != nil {
		return
	}
	tmp := b.StatePath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		b.Log.Error("não consegui salvar o estado do bot", "err", err)
		return
	}
	os.Rename(tmp, b.StatePath)
}

var commands = []Command{
	{"menu", "Menu com botões"},
	{"clips", "Passar os clipes da matilha: /clips ou /clips nome"},
	{"enviar", "Mandar um clipe pro site (vídeo ou link)"},
	{"clip", "O clip da semana"},
	{"mix", "Marcar um mix: /mix hoje 22h mirage"},
	{"placar", "Placar do jogo do mix: /placar 13 9"},
	{"eusou", "Dizer quem você é na matilha: /eusou nick"},
	{"matilha", "Entrar na matilha: /matilha link-da-steam"},
	{"configurar", "Ligar os clipes automáticos das suas partidas (no privado)"},
	{"fila", "Seus clipes automáticos: fila, tempo e últimos clipes"},
	{"gravar", "Pedir o clipe de uma partida: /gravar CSGO-..."},
	{"lances", "Escolher um lance das últimas partidas e pedir o clipe"},
	{"top", "Top 5 da Nota do Grupo"},
	{"rank", "Um rank: /rank aim, /rank premier, /rank flash_friend..."},
	{"jogador", "Ficha de alguém: /jogador nome"},
	{"partidas", "Últimas partidas da matilha"},
	{"mapas", "Onde a matilha ganha e onde apanha"},
	{"dupla", "As duplas que mais ganham juntas"},
	{"postar", "Mostrar a última dupla aqui"},
	{"fato", "Um fun fact da matilha"},
	{"cheater", "Só da matilha: lista e desmarca partidas com cheater"},
	{"overwatch", "Mandar a demo de um suspeito pra matilha julgar"},
	{"assinar", "Receber os avisos automáticos neste chat"},
	{"parar", "Parar os avisos neste chat"},
	{"ajuda", "O que eu sei fazer"},
}

// No privado não tem aviso para assinar; no grupo não tem /eusou nem /cheater, que são coisa de cada um e só valem no privado.
func scopedCommands(drop ...string) []Command {
	var out []Command
	for _, c := range commands {
		if !slices.Contains(drop, c.Command) {
			out = append(out, c)
		}
	}
	return out
}

const (
	botDescription = "O bot da Bad News Furs.\n\nRank de CS2 da matilha com os números do Leetify, os clipes da galera e o mix com time sorteado.\n\nTem clipe bom? Manda aqui que vai pro site."
	botShort       = "Rank, clipes e mix da matilha Bad News Furs. Manda seu clipe aqui que vai pro site."
)

// Run fica no long polling até o contexto acabar.
func (b *Bot) Run(ctx context.Context) {
	for {
		me, err := b.TG.GetMe(ctx)
		if err == nil {
			b.username = me.Username
			break
		}
		b.Log.Error("telegram getMe falhou", "err", err)
		if !sleep(ctx, 30*time.Second) {
			return
		}
	}
	for _, sc := range []struct {
		scope string
		cmds  []Command
	}{
		{"", commands},
		{"all_private_chats", scopedCommands("assinar", "parar")},
		{"all_group_chats", scopedCommands("eusou", "cheater", "configurar")},
	} {
		if err := b.TG.SetCommands(ctx, sc.cmds, sc.scope); err != nil {
			b.Log.Warn("setMyCommands falhou", "scope", sc.scope, "err", err)
		}
	}
	if err := b.TG.SetDescription(ctx, botDescription, botShort); err != nil {
		b.Log.Warn("setMyDescription falhou", "err", err)
	}
	b.Log.Info("bot no ar", "username", b.username)
	if b.Subs != nil || b.Mixes != nil {
		go b.watchSubs(ctx)
	}
	if b.Cases != nil {
		go b.watchCases(ctx)
	}
	if b.Board != nil {
		go b.watchRenders(ctx)
	}

	for ctx.Err() == nil {
		b.mu.Lock()
		offset := b.state.Offset
		b.mu.Unlock()
		ups, err := b.TG.GetUpdates(ctx, offset, 50)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ae *APIError
			wait := 5 * time.Second
			if errors.As(err, &ae) && ae.Code == 409 {
				// Outra instância ainda está no polling (troca de versão); espera ela sair.
				wait = 10 * time.Second
			}
			b.Log.Warn("getUpdates falhou", "err", err)
			sleep(ctx, wait)
			continue
		}
		for _, u := range ups {
			b.safeHandle(ctx, u)
			b.mu.Lock()
			b.state.Offset = u.UpdateID + 1
			b.saveState()
			b.mu.Unlock()
		}
	}
}

// safeHandle isola um update que cause pânico: o offset é salvo depois do handle, e sem isso
// o mesmo update derrubaria o processo a cada reinício.
func (b *Bot) safeHandle(ctx context.Context, u Update) {
	defer func() {
		if r := recover(); r != nil {
			b.Log.Error("pânico ao tratar um update, ignorando", "update", u.UpdateID, "err", r)
		}
	}()
	b.handle(ctx, u)
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// OnView recebe cada atualização dos dados e manda os avisos para os chats assinados.
func (b *Bot) OnView(ctx context.Context, v *stats.View, now time.Time) {
	b.mu.Lock()
	b.view = v
	cfg := party.Load(b.avisoPath())
	events := DiffCom(v, b.state, now, b.Site, cfg)
	weeks := b.claimWeek(v, now)
	var callChats []int64
	var playing []*stats.Player
	if !b.quiet(now) {
		// Chamado de mix de madrugada não espera a manhã: ninguém vai jogar às 9h por causa dele.
		callChats, playing = b.claimMixCall(v, now)
	}
	online := b.state.claimPlaying(v, now, cfg.AutoMin())
	mStart, mEnd, monthly := b.claimMonthly(now)
	bans := b.claimBans(v, now)
	chats := make([]int64, 0, len(b.state.Chats))
	for id := range b.state.Chats {
		chats = append(chats, id)
	}
	b.saveState()
	b.mu.Unlock()

	b.flushHeld(ctx, now)
	b.refreshAtos(ctx, v)
	b.checkMixes(ctx, v, now)
	b.remindMixes(ctx, now)
	b.expireMixes(ctx, now)
	for _, id := range callChats {
		b.sendOut(ctx, id, b.mixCall(playing), 0)
	}
	if len(chats) == 0 {
		return
	}
	fctx, feed := b.feed(ctx, chats)
	if len(online) > 0 {
		o := b.playingCall(online)
		b.DiscordPost(ctx, o)
		for _, id := range feed {
			if slices.Contains(callChats, id) && threadOf(fctx) == 0 {
				// O chamado do mix já disse quem está no jogo.
				continue
			}
			b.sendOut(fctx, id, o, 0)
		}
	}
	for _, text := range bans {
		b.DiscordPost(ctx, Out{Text: text})
		for _, id := range feed {
			b.send(fctx, id, text, 0)
		}
	}
	if monthly {
		for _, id := range chats {
			if id < 0 {
				b.sendMonthly(WithThread(ctx, 0), id, v, mStart, mEnd, "")
			}
		}
	}
	if len(events) > 0 {
		b.sendEvents(fctx, feed, events)
	}
	b.jogadasAtrasadas(fctx, v, now, feed)
	for _, week := range weeks {
		b.DiscordPost(ctx, week)
		for _, id := range chats {
			b.postMain(ctx, id, week, now)
		}
	}
}

const teamInviteURL = "https://allstar.gg/team/bad-news-furs/YaD-di2f?ref=609c909e92b92331538815c4"

// SendTeamInvite manda o convite do time no Allstar uma vez para os chats assinados.
func (b *Bot) SendTeamInvite(ctx context.Context) {
	b.mu.Lock()
	if b.state.TeamInvite || len(b.state.Chats) == 0 {
		b.mu.Unlock()
		return
	}
	b.state.TeamInvite = true
	chats := make([]int64, 0, len(b.state.Chats))
	for id := range b.state.Chats {
		chats = append(chats, id)
	}
	b.saveState()
	b.mu.Unlock()
	o := Out{
		Text: "Time da matilha no Allstar\nA matilha tem um time no Allstar com plano pago. Quem entra ganha a logo e os outros benefícios do plano.\n<a href=\"" + teamInviteURL + "\">Entrar no time</a>",
		KB: Keyboard{{
			{Text: "Entrar no time", URL: teamInviteURL},
			{Text: "Ver os clips", URL: b.Site + "/clips"},
		}},
	}
	for _, id := range chats {
		b.sendOut(ctx, id, o, 0)
	}
}

func (b *Bot) avisoPath() string {
	if b.AvisoPath != "" {
		return b.AvisoPath
	}
	if b.StatePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(b.StatePath), "aviso.json")
}

// cmdPostar publica, no chat que pediu, o aviso de uma dupla, quando o automático está acima de 2.
func (b *Bot) cmdPostar(ctx context.Context, m *Message, arg string) {
	b.mu.Lock()
	_, ok := b.state.Chats[m.Chat.ID]
	v := b.view
	cfg := party.Load(b.avisoPath())
	b.mu.Unlock()
	if !ok {
		b.send(ctx, m.Chat.ID, "Eu só posto a dupla nos chats que pediram /assinar.", m.MessageID)
		return
	}
	ev, msg := PostarDupla(v, arg, time.Now().UTC(), b.Site, cfg)
	if msg != "" {
		b.send(ctx, m.Chat.ID, msg, m.MessageID)
		return
	}
	b.sendParty(ctx, []int64{m.Chat.ID}, ev)
}

func (b *Bot) sendEvents(ctx context.Context, chats []int64, events []Event) {
	var rest []Event
	for _, e := range events {
		if strings.HasPrefix(e.Key, "party:") {
			b.paceParty(ctx)
			b.sendParty(ctx, chats, e)
			continue
		}
		rest = append(rest, e)
	}
	if len(rest) == 0 {
		return
	}
	o := Out{Text: compose(rest), KB: eventsKeyboard(b.Site, rest)}
	for _, e := range rest {
		if e.Photo != "" {
			o.Photo = e.Photo
			break
		}
	}
	for _, id := range chats {
		b.sendOut(ctx, id, o, 0)
	}
	b.DiscordPost(ctx, o)
}

func compose(events []Event) string {
	slices.SortStableFunc(events, func(a, b Event) int { return cmp.Compare(a.Prio, b.Prio) })
	shown := events[:min(maxEventsPerMessage, len(events))]
	parts := make([]string, len(shown))
	for i, e := range shown {
		parts[i] = e.Text
	}
	text := strings.Join(parts, "\n\n")
	if rest := len(events) - len(shown); rest > 0 {
		text += fmt.Sprintf("\n\nE mais %d novidades no site.", rest)
	}
	return text
}

// eventsKeyboard abre a página da partida quando o aviso é de um jogo.
// Nos outros avisos continua indo para a home.
func eventsKeyboard(site string, events []Event) Keyboard {
	order := slices.Clone(events)
	slices.SortStableFunc(order, func(a, b Event) int { return cmp.Compare(a.Prio, b.Prio) })
	shown := order[:min(maxEventsPerMessage, len(order))]
	for _, e := range shown {
		if strings.HasPrefix(e.Key, "party:") && e.URL != "" {
			return Keyboard{{{Text: "Ver a partida", URL: e.URL}, {Text: "Menu", Data: "c:menu"}}}
		}
	}
	return Keyboard{{{Text: "Abrir o site", URL: site}, {Text: "Menu", Data: "c:menu"}}}
}

func (b *Bot) send(ctx context.Context, chat int64, text string, reply int64) {
	b.sendOut(ctx, chat, Out{Text: text}, reply)
}

// sendParty manda o texto do jogo e, se o clipe já saiu, responde essa mensagem com o vídeo.
func (b *Bot) sendParty(ctx context.Context, chats []int64, ev Event) {
	if ev.Bare {
		// Aviso de cheater: só o texto, sem foto, botões, menções nem a jogada respondendo depois.
		for _, id := range chats {
			b.sendOut(ctx, id, Out{Text: ev.Text}, 0)
		}
		b.DiscordPost(ctx, Out{Text: ev.Text})
		return
	}
	b.DiscordPost(ctx, Out{Text: ev.Text, Photo: ev.Photo, KB: eventsKeyboard(b.Site, []Event{ev})})
	o := Out{Text: b.comMencoes(ev.Text), Photo: ev.Photo, KB: eventsKeyboard(b.Site, []Event{ev})}
	msgs := map[string]int64{}
	for _, id := range chats {
		if mid := b.sendOutID(ctx, id, o, 0); mid != 0 {
			msgs[fmt.Sprint(id)] = mid
		}
	}
	match := partyMatchID(ev.Key)
	b.mu.Lock()
	b.guardarAviso(match, msgs)
	b.saveState()
	b.mu.Unlock()
	if ev.Video != "" {
		b.enviarJogada(ctx, match, ev.ClipID, ev.ClipPlay, ev.Video, ev.ClipTitle, ev.ClipSteam, chats)
	}
}

func partyMatchID(key string) string {
	rest := strings.TrimPrefix(key, "party:")
	if i := strings.LastIndex(rest, ":"); i > 0 {
		return rest[:i]
	}
	return rest
}

func (b *Bot) guardarAviso(match string, msgs map[string]int64) {
	if match == "" {
		return
	}
	if b.state.Jogadas == nil {
		b.state.Jogadas = map[string]jogadaPost{}
	}
	j := b.state.Jogadas[match]
	if j.Msgs == nil {
		j.Msgs = map[string]int64{}
	}
	for id, mid := range msgs {
		if mid != 0 {
			j.Msgs[id] = mid
		}
	}
	if j.At == 0 {
		j.At = time.Now().Unix()
	}
	b.state.Jogadas[match] = j
}

// jogadasAtrasadas manda o clipe que apareceu depois do aviso, respondendo a mensagem do jogo.
func (b *Bot) jogadasAtrasadas(ctx context.Context, v *stats.View, now time.Time, chats []int64) {
	if v == nil {
		return
	}
	min := party.Load(b.avisoPath()).AutoMin()
	for _, it := range v.Feed {
		if now.Sub(it.At) > eventWindow {
			break
		}
		c, ok := clipDaPartida(v, it)
		if !ok {
			continue
		}
		b.mu.Lock()
		j := b.state.Jogadas[it.MatchID]
		posted := len(j.Msgs) > 0
		announced := b.state.partyAnunciada(it.MatchID)
		b.mu.Unlock()
		if !posted && !(announced && len(it.Players) >= min) {
			continue
		}
		b.enviarJogada(ctx, it.MatchID, c.ID, c.Play, c.URL, c.Title, c.SteamID, chats)
	}
}

func (s *State) partyAnunciada(id string) bool {
	if id == "" || s == nil {
		return false
	}
	prefix := "party:" + id + ":"
	for k := range s.Announced {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

func (b *Bot) enviarJogada(ctx context.Context, match, clipID string, play float64, raw, title, steam string, chats []int64) {
	if match == "" || raw == "" {
		return
	}
	b.mu.Lock()
	j := b.state.Jogadas[match]
	if j.Clip == clipID || (j.Clip != "" && play <= j.Play) {
		b.mu.Unlock()
		return
	}
	msgs := map[string]int64{}
	for id, mid := range j.Msgs {
		msgs[id] = mid
	}
	b.mu.Unlock()
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	who := ""
	if steam != "" {
		who = b.who(v, steam)
	}
	legenda := jogadaLegenda(who, title, raw, resultadoDaPartida(v, match))
	dwho := ""
	if steam != "" {
		dwho = "<b>" + esc(clipName(v, steam)) + "</b>"
	}
	b.DiscordPost(ctx, Out{Text: jogadaLegenda(dwho, title, raw, resultadoDaPartida(v, match)), Video: raw})
	for _, id := range chats {
		b.sendOut(ctx, id, Out{Text: legenda, Video: raw}, msgs[fmt.Sprint(id)])
	}
	// Jogada insana também sai no tópico geral, uma por partida, quando os avisos têm tópico próprio.
	main := ""
	b.mu.Lock()
	abalo := b.state.Abalo
	already := b.state.Jogadas[match].Main != ""
	chatsAll := make([]int64, 0, len(b.state.Chats))
	for id := range b.state.Chats {
		chatsAll = append(chatsAll, id)
	}
	b.mu.Unlock()
	if abalo != nil && !already && insana(title, play) {
		for _, id := range chatsAll {
			if id < 0 {
				b.postMain(ctx, id, Out{Text: legenda, Video: raw}, time.Now())
			}
		}
		main = clipID
	}
	b.mu.Lock()
	j = b.state.Jogadas[match]
	j.Clip = clipID
	j.Play = play
	if main != "" {
		j.Main = main
	}
	if j.At == 0 {
		j.At = time.Now().Unix()
	}
	if b.state.Jogadas == nil {
		b.state.Jogadas = map[string]jogadaPost{}
	}
	b.state.Jogadas[match] = j
	b.saveState()
	b.mu.Unlock()
}

func (b *Bot) sendOut(ctx context.Context, chat int64, o Out, reply int64) {
	b.sendOutID(ctx, chat, o, reply)
}

func (b *Bot) sendOutID(ctx context.Context, chat int64, o Out, reply int64) int64 {
	id, err := b.TG.SendOut(ctx, chat, o, reply)
	var ae *APIError
	if errors.As(err, &ae) && ae.Code == 429 && ae.RetryAfter > 0 {
		sleep(ctx, time.Duration(ae.RetryAfter)*time.Second)
		id, err = b.TG.SendOut(ctx, chat, o, reply)
	}
	if err == nil {
		return id
	}
	b.Log.Warn("sendMessage falhou", "chat", chat, "err", err)
	if errors.As(err, &ae) && (ae.Code == 403 || (ae.Code == 400 && strings.Contains(ae.Description, "chat not found"))) {
		b.mu.Lock()
		delete(b.state.Chats, chat)
		b.saveState()
		b.mu.Unlock()
	}
	return 0
}

func (b *Bot) handle(ctx context.Context, u Update) {
	if q := u.CallbackQuery; q != nil {
		b.handleCallback(ctx, q)
		return
	}
	if q := u.InlineQuery; q != nil {
		b.handleInline(ctx, q)
		return
	}
	m := u.Message
	if m == nil || (m.From != nil && m.From.IsBot) {
		return
	}
	// Mensagem num tópico do fórum (a Central do Abalo): toda resposta sai no mesmo tópico.
	// Sem isso, resposta que não cita a mensagem cai no tópico geral, e para quem mandou
	// parece que a bot não respondeu.
	ctx = topicCtx(ctx, m)
	b.noteUser(m)
	text := strings.TrimSpace(m.Text)
	if text == "" && m.VideoFile() != nil {
		cap := strings.TrimSpace(m.Caption)
		if strings.HasPrefix(cap, "/") || pedePerfeitinha(cap) {
			text = cap
		}
	}
	if pedePerfeitinha(text) {
		b.mu.Lock()
		v := b.view
		b.mu.Unlock()
		b.cmdEnviar(ctx, m, "", v)
		return
	}
	if !strings.HasPrefix(text, "/") {
		if m.Chat.Type == "private" {
			b.handlePrivate(ctx, m)
		}
		return
	}
	cmd, arg, _ := strings.Cut(text, " ")
	cmd = strings.ToLower(strings.TrimPrefix(cmd, "/"))
	if name, target, ok := strings.Cut(cmd, "@"); ok {
		if !strings.EqualFold(target, b.username) {
			return
		}
		cmd = name
	}
	arg = strings.TrimSpace(arg)
	if cmd == "start" && strings.HasPrefix(arg, "c_") {
		b.deliverClip(ctx, m, arg)
		return
	}
	if cmd == "start" && strings.HasPrefix(arg, cheatStart) {
		b.askCheater(ctx, m, strings.TrimPrefix(arg, cheatStart))
		return
	}
	if cmd == "cheater" {
		b.cheaterCmd(ctx, m, arg)
		return
	}
	if cmd == "start" && (arg == "enviar" || arg == "clips" || arg == "eusou" || arg == "mix" || arg == "demos" || arg == "configurar" || arg == "fila" || arg == owStart) {
		cmd, arg = arg, ""
	}
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	switch cmd {
	case "enviar", "mandar", "clipe":
		b.cmdEnviar(ctx, m, arg, v)
		return
	case "mix":
		b.cmdMix(ctx, m, arg, v)
		return
	case "overwatch":
		b.cmdOverwatch(ctx, m, v)
		return
	case "mensal":
		b.cmdMensal(ctx, m, arg, v)
		return
	case "abalo":
		b.cmdAbalo(ctx, m, arg)
		return
	case "novidades":
		b.cmdNovidades(ctx, m)
		return
	case "placar":
		b.cmdPlacar(ctx, m, arg)
		return
	case "demos":
		b.cmdDemos(ctx, m, arg, v)
		return
	case "configurar", "configura", "cadastrar":
		b.cmdConfigurar(ctx, m, v)
		return
	case "fila", "meusclipes":
		b.cmdFila(ctx, m, v)
		return
	case "gravar":
		b.cmdGravar(ctx, m, arg, v)
		return
	case "lances", "lance":
		b.sendOut(ctx, m.Chat.ID, b.lancesList(v), m.MessageID)
		return
	case "matilha", "entrar":
		b.cmdMatilha(ctx, m, arg, v)
		return
	case "eusou":
		if text := b.cmdEuSou(ctx, m.Chat, m.From, arg, v, nil); text != "" {
			b.send(ctx, m.Chat.ID, text, m.MessageID)
		}
		return
	case "postar":
		b.cmdPostar(ctx, m, arg)
		return
	case "clips":
		steam := ""
		if arg != "" {
			var p *stats.Player
			if v != nil {
				p = v.FindPlayer(arg)
			}
			if p == nil {
				b.send(ctx, m.Chat.ID, "Não achei esse nick. Manda /clips sem nada pra ver todos.", m.MessageID)
				return
			}
			steam = p.ID
		}
		b.sendOut(ctx, m.Chat.ID, b.browse(v, steam, 0), m.MessageID)
		return
	}
	if o := b.Answer(cmd, arg, m.Chat, v); o.Text != "" {
		b.sendOut(ctx, m.Chat.ID, o, m.MessageID)
	}
}

// handlePrivate: no privado, vídeo ou link vira clipe; texto logo depois de mandar vira o título.
func (b *Bot) handlePrivate(ctx context.Context, m *Message) {
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	if b.setupText(ctx, m, v) {
		return
	}
	if b.Subs != nil {
		if m.VideoFile() != nil {
			b.submitVideo(ctx, m, m, "", v)
			return
		}
		if link, rest, ok := subs.FindLink(m.Text + " " + m.Caption); ok {
			b.submitLink(ctx, m, link, rest, v)
			return
		}
		if strings.TrimSpace(m.Text) != "" && b.maybeTitle(ctx, m, v) {
			return
		}
	}
	if strings.TrimSpace(m.Text) != "" || m.HasMedia() {
		o := Out{Text: "Oi. Se for clipe, manda o vídeo ou cola o link que eu coloco no site. Pro resto, o menu tá aqui embaixo.", KB: b.menuKB()}
		b.sendOut(ctx, m.Chat.ID, o, m.MessageID)
	}
}

// replace troca a mensagem do botão pela resposta. Texto edita texto, mídia edita mídia;
// quando o tipo muda, manda a nova e apaga a velha, para o chat não encher.
func (b *Bot) replace(ctx context.Context, m *Message, o Out) {
	if m == nil {
		return
	}
	kind, _ := o.media()
	if (kind != "") == m.HasMedia() && (kind == "" || len([]rune(o.Text)) <= captionMax) {
		err := b.TG.Edit(ctx, m.Chat.ID, m.MessageID, o)
		if err == nil {
			return
		}
		b.Log.Info("não deu para editar, mandando nova", "err", err)
	}
	b.sendOut(ctx, m.Chat.ID, o, 0)
	if err := b.TG.Delete(ctx, m.Chat.ID, m.MessageID); err != nil {
		b.Log.Info("não deu para apagar a mensagem antiga", "err", err)
	}
}

// watchSubs refaz o site quando a lista de clipes manuais muda na outra instância.
// A bot não posta clipe manual no grupo: quem quer mostrar encaminha.
func (b *Bot) watchSubs(ctx context.Context) {
	last := ""
	for sleep(ctx, 20*time.Second) {
		sig := ""
		if b.Subs != nil {
			for _, c := range b.Subs.List() {
				sig += c.ID + c.SteamID + c.Title + c.MixID + ";"
			}
		}
		if b.Mixes != nil {
			for _, m := range b.Mixes.List() {
				sig += fmt.Sprintf("%s%s%d%d;", m.ID, m.State, len(m.Players), m.Next())
			}
		}
		if sig != last && last != "" && b.OnSubs != nil {
			b.OnSubs()
		}
		last = sig
	}
}

// handleCallback responde o clique e manda a resposta como mensagem nova no mesmo chat.
// handleCallback responde o clique e troca a própria mensagem pela resposta, sem encher o chat.
func (b *Bot) handleCallback(ctx context.Context, q *CallbackQuery) {
	toast := ""
	defer func() {
		if err := b.TG.AnswerCallback(ctx, q.ID, toast); err != nil {
			b.Log.Warn("answerCallbackQuery falhou", "err", err)
		}
	}()
	if q.Message == nil {
		return
	}
	ctx = topicCtx(ctx, q.Message)
	kind, arg, _ := strings.Cut(q.Data, ":")
	if kind == "mk" || kind == "um" || kind == "nx" {
		b.cheaterCallback(ctx, q, kind, arg)
		return
	}
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	var cmd string
	switch kind {
	case "c":
		cmd = arg
		arg = ""
	case "r":
		cmd = "rank"
	case "p":
		cmd = "jogador"
	case "n":
		b.replace(ctx, q.Message, b.browseCallback(arg, v))
		return
	case "w", "x", "u":
		toast = b.subCallback(ctx, q, kind, arg, v)
		return
	case "m":
		toast = b.mixCallback(ctx, q, arg, v)
		return
	case "M":
		toast = b.mixFromCall(ctx, q, v)
		return
	case "e":
		if text := b.cmdEuSou(ctx, q.Message.Chat, q.From, arg, v, q.Message); text != "" {
			toast = text
		}
		return
	case "k", "g", "z":
		toast = b.clipDecide(ctx, q, kind, arg, v)
		return
	case "ow":
		toast = b.caseVote(ctx, q, arg)
		return
	case "L":
		toast = b.lancesCallback(ctx, q, arg, v)
		return
	case "od":
		toast = b.caseDemo(ctx, q, arg)
		return
	default:
		return
	}
	switch cmd {
	case "assinar", "parar":
		return
	case "clips":
		b.replace(ctx, q.Message, b.browse(v, "", 0))
		return
	case "mix":
		b.replace(ctx, q.Message, Out{Text: mixHelp(), KB: Keyboard{{{Text: "Menu", Data: "c:menu"}}}})
		return
	case "enviar":
		if q.Message.Chat.Type == "private" {
			m := &Message{MessageID: 0, Chat: q.Message.Chat, From: q.From}
			b.cmdEnviar(ctx, m, "", v)
			return
		}
		toast = "Responde o vídeo com /enviar aqui no grupo, ou me chama no privado."
		return
	case "eusou":
		b.cmdEuSou(ctx, q.Message.Chat, q.From, "", v, q.Message)
		return
	}
	if o := b.Answer(cmd, arg, q.Message.Chat, v); o.Text != "" {
		b.replace(ctx, q.Message, o)
	}
}

// Answer é o Reply com foto e botões.
func (b *Bot) Answer(cmd, arg string, chat Chat, v *stats.View) Out {
	if cmd == "menu" || cmd == "start" {
		return Out{Text: menuText(), Photo: b.Site + "/s/og.png?v=raposa", KB: b.menuKB()}
	}
	if cmd == "ajuda" || cmd == "help" {
		return Out{Text: b.Reply(cmd, arg, chat, v), KB: b.menuKB()}
	}
	o := Out{Text: b.Reply(cmd, arg, chat, v)}
	if o.Text == "" || v == nil {
		return o
	}
	back := []Button{{Text: "Menu", Data: "c:menu"}}
	switch cmd {
	case "top":
		if r := v.Ranking("nota"); r != nil && len(r.Entries) > 0 {
			lead := v.ByID[r.Entries[0].ID]
			o.Photo = lead.AvatarFull
			o.KB = Keyboard{{{Text: "Ficha do alfa", Data: "p:" + lead.ID}, {Text: "Outros ranks", Data: "c:ranks"}}, back}
		}
	case "rank", "ranks":
		id := findRanking(arg)
		if arg == "" || id == "" {
			o.Text = "Escolhe um rank:"
			o.KB = append(rankKB(), back)
			return o
		}
		if r := v.Ranking(id); r != nil && len(r.Entries) > 0 {
			o.Photo = v.ByID[r.Entries[0].ID].AvatarFull
		}
		o.KB = Keyboard{{{Text: "Ver no site", URL: b.Site + "/ranks#" + id}, {Text: "Outros ranks", Data: "c:ranks"}}, back}
	case "jogador", "player", "perfil":
		if p := v.FindPlayer(arg); arg != "" && p != nil {
			o.Photo = p.AvatarFull
			o.KB = Keyboard{{{Text: "Ficha no site", URL: b.Site + "/player/" + p.ID}, {Text: "View on Leetify", URL: p.LeetifyURL}}, back}
		}
	case "clip":
		if v.Week != nil {
			o.Video = v.Week.Clip.URL
			o.KB = Keyboard{{{Text: "Ver no site", URL: b.Site + "/clips#c-" + v.Week.Clip.ID}, {Text: "No Allstar", URL: "https://allstar.gg/clip?clip=" + v.Week.Clip.ID}}, {{Text: "Mais clipes", Data: "c:clips"}}, back}
		}
	case "partidas":
		o.KB = Keyboard{{{Text: "Abrir o site", URL: b.Site}}, back}
		if b.Board != nil {
			o.KB = Keyboard{{{Text: "Pedir clipe de um lance", Data: "L:l"}}, {{Text: "Abrir o site", URL: b.Site}}, back}
		}
	case "mapas", "dupla", "duplas":
		o.KB = Keyboard{{{Text: "Abrir o site", URL: b.Site}}, back}
	case "fato", "meme", "funfact", "curiosidade":
		o.KB = Keyboard{{{Text: "Outro fato", Data: "c:fato"}}, back}
	}
	return o
}

func menuText() string {
	return "<b>Bad News Furs</b>\nQuem tá carregando, quem tá sendo carregado e os clipes da matilha. Números do Leetify.\n\nTem clipe bom? Joga no meu privado que vai pro site. Mix é /mix no grupo."
}

// dcMenuText é o menu no Discord, onde o clipe vai pelo /enviar e o mix é o mesmo do grupo.
func dcMenuText() string {
	return "<b>Bad News Furs</b>\nQuem tá carregando, quem tá sendo carregado e os clipes da matilha. Números do Leetify.\n\nTem clipe bom? /enviar que vai pro site. Mix é /mix, o mesmo lobby do grupo do Telegram."
}

func (b *Bot) menuKB() Keyboard {
	kb := Keyboard{
		{{Text: "Clipes", Data: "c:clips"}, {Text: "Clip da semana", Data: "c:clip"}},
	}
	if b.Mixes != nil {
		kb = append(kb, []Button{{Text: "Mix", Data: "c:mix"}})
	}
	if b.Subs != nil {
		kb = append(kb, []Button{{Text: "Mandar clipe", Data: "c:enviar"}})
	}
	if b.Board != nil {
		kb = append(kb, []Button{{Text: "Lances das partidas", Data: "L:l"}})
	}
	return append(kb,
		[]Button{{Text: "Top 5", Data: "c:top"}, {Text: "Ranks", Data: "c:ranks"}},
		[]Button{{Text: "Partidas", Data: "c:partidas"}, {Text: "Mapas", Data: "c:mapas"}},
		[]Button{{Text: "Duplas", Data: "c:dupla"}, {Text: "Fun fact", Data: "c:fato"}},
		[]Button{{Text: "Abrir o site", URL: b.Site}},
	)
}

func rankKB() Keyboard {
	var kb Keyboard
	var row []Button
	for _, d := range allRankings() {
		row = append(row, Button{Text: d.Title, Data: "r:" + d.ID})
		if len(row) == 2 {
			kb = append(kb, row)
			row = nil
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	return kb
}

// Reply monta a resposta de um comando. Separado do envio para dar para testar.
func (b *Bot) Reply(cmd, arg string, chat Chat, v *stats.View) string {
	switch cmd {
	case "start", "ajuda", "help":
		return helpText(b.Site, b.username)
	case "assinar", "subscribe":
		b.mu.Lock()
		b.state.Chats[chat.ID] = cmp.Or(chat.Title, chat.Type)
		b.saveState()
		b.mu.Unlock()
		return "Pronto. Agora eu aviso aqui quando alguém virar o topo da matilha, fizer ACE ou emendar sequência, quando a matilha jogar em party, quando sair o clip da semana e quando der pra marcar mix. Pra parar: /parar"
	case "parar", "stop":
		b.mu.Lock()
		delete(b.state.Chats, chat.ID)
		b.saveState()
		b.mu.Unlock()
		return "Beleza, parei os avisos aqui. Os comandos continuam funcionando."
	case "site":
		return b.Site
	}
	if v == nil {
		return "Ainda tô buscando os dados no Leetify. Tenta de novo em um minuto."
	}
	switch cmd {
	case "top":
		return rankText(v, "nota", 5, b.Site)
	case "rank", "ranks":
		if arg == "" {
			return rankList()
		}
		id := findRanking(arg)
		if id == "" {
			return "Não conheço esse rank.\n\n" + rankList()
		}
		return rankText(v, id, 5, b.Site)
	case "jogador", "player", "perfil":
		p := v.FindPlayer(arg)
		if arg == "" || p == nil {
			return "Manda o nome junto, tipo <code>/jogador zinnk</code>."
		}
		return playerText(v, p, b.Site)
	case "partidas":
		return feedText(v, 5)
	case "mapas":
		return mapsText(v)
	case "dupla", "duplas":
		return duoText(v)
	case "fato", "meme", "funfact", "curiosidade":
		return b.factText(v)
	case "clip":
		return b.weekReply(v)
	}
	return ""
}

func helpText(site, username string) string {
	var sb strings.Builder
	sb.WriteString("<b>Bad News Furs</b>, o bot da matilha.\n\n")
	sb.WriteString("<b>Clipes</b>\n")
	sb.WriteString("• Escreve <b>mande a perfeitinha</b> e depois envia o vídeo ou o link. No grupo, responde o vídeo com essa frase.\n")
	sb.WriteString("• /clips passa os clipes com setas. /clips nome mostra os de alguém.\n")
	if username != "" {
		sb.WriteString("• Em qualquer chat, escreve @" + username + " e o que procura (ace, faca, um nick) pra mandar um clipe ali.\n")
	}
	sb.WriteString("• /eusou nick liga seu Telegram ao seu nick, pra eu te marcar.\n")
	sb.WriteString("• Não tá na matilha ainda? /matilha com o link do seu perfil da Steam te coloca, se você estiver no grupo.\n")
	sb.WriteString("• /demos no privado liga os clipes automáticos: o gravador da BNF pega a demo das suas partidas e grava os lances.\n\n")
	sb.WriteString("<b>Mix</b>\n")
	sb.WriteString("• /mix hoje 22h mirage abre a lista no grupo. Cada um entra no botão Tô dentro e eu sorteio times equilibrados pela Nota do Grupo.\n")
	sb.WriteString("• /placar 13 9 anota o jogo. Se a partida cair no Leetify, eu anoto sozinho.\n")
	sb.WriteString("• " + expireRule() + "\n\n")
	sb.WriteString("<b>Cheater</b>\n")
	sb.WriteString("• " + cheatRule() + "\n\n")
	sb.WriteString("<b>Overwatch</b>\n")
	sb.WriteString("• /overwatch no privado dá o link pra subir a demo de um suspeito. O caso sai no grupo e a matilha vota em Cheater, Na dúvida ou Limpo. A demo baixa por um link só seu, que eu mando no privado (botão do cartão ou /overwatch). Em 7 dias fecha pela maioria e a demo é apagada.\n\n")
	sb.WriteString("<b>Tudo que eu sei</b>\n")
	for _, c := range commands {
		fmt.Fprintf(&sb, "/%s · %s\n", c.Command, esc(c.Description))
	}
	fmt.Fprintf(&sb, "\nNúmeros do Leetify. Site: %s", site)
	return sb.String()
}

// allRankings são os ranks do Leetify e os da Steam, na ordem do site.
func allRankings() []stats.RankingDef {
	return append(slices.Clone(stats.Rankings), stats.SteamRankings...)
}

func rankList() string {
	var ids []string
	for _, d := range allRankings() {
		ids = append(ids, fmt.Sprintf("<code>%s</code> %s", d.ID, esc(d.Title)))
	}
	return "Ranks que eu conheço:\n" + strings.Join(ids, "\n")
}

func findRanking(q string) string {
	q = strings.ToLower(strings.TrimSpace(q))
	for _, d := range allRankings() {
		if d.ID == q || strings.ToLower(d.Title) == q {
			return d.ID
		}
	}
	for _, d := range allRankings() {
		if strings.Contains(strings.ToLower(d.Title), q) {
			return d.ID
		}
	}
	return ""
}

func medal(i int) string {
	return fmt.Sprintf("%d.", i+1)
}

func rankText(v *stats.View, id string, n int, site string) string {
	r := v.Ranking(id)
	if r == nil || len(r.Entries) == 0 {
		return "Ninguém tem esse número ainda."
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b>", esc(r.Def.Title))
	if r.Def.Ours {
		sb.WriteString(" (" + stats.Version + ")")
	}
	if r.Def.Steam {
		sb.WriteString(" (Steam)")
	}
	if !r.Def.Desc {
		sb.WriteString(" · menor é melhor")
	}
	sb.WriteString("\n")
	for i, e := range r.Entries[:min(n, len(r.Entries))] {
		pos := fmt.Sprintf("%d.", i+1)
		if i < 3 {
			pos = medal(i)
		}
		fmt.Fprintf(&sb, "%s %s · %s\n", pos, esc(v.ByID[e.ID].Name), web.FormatValue(e.Value, r.Def.Unit, r.Def.Digits))
	}
	if r.Def.Note != "" {
		fmt.Fprintf(&sb, "<i>%s</i>\n", esc(r.Def.Note))
	}
	fmt.Fprintf(&sb, "\n%s/ranks#%s", site, id)
	return sb.String()
}

// steamLines são as linhas com os números da Steam, para quem tem.
func steamLines(p *stats.Player) string {
	var sb strings.Builder
	if f := p.Faceit; f != nil {
		fmt.Fprintf(&sb, "FACEIT: nível %d · %d Elo", f.Level, f.Elo)
		if f.HasStats {
			fmt.Fprintf(&sb, " · K/D %.2f · %d partidas", f.KD, f.Matches)
		}
		sb.WriteString("\n")
	}
	c := p.SteamCS
	if c == nil {
		return sb.String()
	}
	if c.HasTime {
		fmt.Fprintf(&sb, "CS2: %d h no total, %.1f h nas últimas 2 semanas\n", c.Hours(), c.Hours2W())
	}
	if c.HasStats {
		fmt.Fprintf(&sb, "Carreira: K/D %.2f · HS %.1f%% · %d partidas, %.0f%% ganhas\n", c.KD(), c.HS(), c.Matches, c.WinRate())
	}
	return sb.String()
}

func playerText(v *stats.View, p *stats.Player, site string) string {
	if !p.Available() {
		reason := map[string]string{"not_found": "não tem conta no Leetify", "private": "está com o perfil privado no Leetify"}[string(p.Status)]
		if reason == "" {
			reason = "está sem dados do Leetify agora"
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "<b>%s</b>", esc(p.Name))
		if p.Playing {
			sb.WriteString(" · no CS2 agora")
		}
		if lines := steamLines(p); lines != "" {
			fmt.Fprintf(&sb, "\n%s<i>Pela Steam, porque %s %s.</i>\n", lines, esc(p.Name), reason)
		} else {
			fmt.Fprintf(&sb, " %s, e a Steam também não mostra os números.\n", reason)
		}
		fmt.Fprintf(&sb, "\n%s/player/%s", site, p.ID)
		return sb.String()
	}
	pr := p.Profile
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b>", esc(p.Name))
	if p.Position > 0 {
		fmt.Fprintf(&sb, " · %dº na Nota do Grupo", p.Position)
	}
	if p.Playing {
		sb.WriteString(" · no CS2 agora")
	}
	fmt.Fprintf(&sb, "\nNota do Grupo: %s\n", web.FormatPtr(p.ScoreValue(), stats.UnitPlain, 1))
	fmt.Fprintf(&sb, "Premier: %s · Leetify Rating: %s\n", web.FormatPtr(pr.Ranks.Premier, stats.UnitPremier, 0), web.FormatPtr(pr.Ranks.Leetify, stats.UnitSigned, 2))
	fmt.Fprintf(&sb, "Aim %s · Positioning %s · Utility %s\n", web.FormatPtr(pr.Rating.Aim, stats.UnitInt, 0), web.FormatPtr(pr.Rating.Positioning, stats.UnitInt, 0), web.FormatPtr(pr.Rating.Utility, stats.UnitInt, 0))
	fmt.Fprintf(&sb, "Head Accuracy %s · Reaction Time %s\n", web.FormatPtr(pr.Stats.AccuracyHead, stats.UnitPercent, 1), web.FormatPtr(pr.Stats.ReactionTimeMs, stats.UnitMs, 0))
	if p.KD != nil {
		fmt.Fprintf(&sb, "K/D recente: %s · Aces: %d\n", web.FormatPtr(p.KD, stats.UnitPlain, 2), p.Aces)
	}
	if len(p.Form) > 0 {
		var f strings.Builder
		for _, o := range p.Form {
			f.WriteString(map[string]string{"win": "V", "loss": "D"}[o])
			if o != "win" && o != "loss" {
				f.WriteString("E")
			}
		}
		fmt.Fprintf(&sb, "Últimas: %s\n", f.String())
	}
	sb.WriteString(steamLines(p))
	fmt.Fprintf(&sb, "\n%s/player/%s\n<a href=\"%s\">View on Leetify</a>", site, p.ID, p.LeetifyURL)
	return sb.String()
}

func feedText(v *stats.View, n int) string {
	if len(v.Feed) == 0 {
		return "Nenhuma partida recente. A matilha tá dormindo."
	}
	var sb strings.Builder
	sb.WriteString("<b>Últimas partidas</b>\n")
	for _, it := range v.Feed[:min(n, len(v.Feed))] {
		names := make([]string, 0, len(it.Players))
		for _, fp := range it.Players {
			names = append(names, fmt.Sprintf("%s %d/%d", esc(v.ByID[fp.ID].Name), fp.Kills, fp.Deaths))
		}
		icon := map[string]string{"win": "V", "loss": "D"}[it.Outcome]
		if icon == "" {
			icon = "E"
		}
		fmt.Fprintf(&sb, "%s %s %d–%d · %s\n", icon, esc(web.MapName(it.Map)), it.MyScore, it.TheirScore, strings.Join(names, ", "))
	}
	return sb.String()
}

func mapsText(v *stats.View) string {
	var list []stats.GroupMap
	for _, m := range v.Maps {
		if m.Matches >= 5 {
			list = append(list, m)
		}
	}
	if len(list) == 0 {
		return "Ainda falta partida para falar de mapa."
	}
	slices.SortFunc(list, func(a, b stats.GroupMap) int { return cmp.Compare(b.Wins*a.Matches, a.Wins*b.Matches) })
	var sb strings.Builder
	sb.WriteString("<b>Onde a matilha ganha</b>\n")
	for _, m := range list[:min(3, len(list))] {
		fmt.Fprintf(&sb, "%s · %d%% em %d partidas\n", esc(web.MapName(m.Map)), m.Wins*100/m.Matches, m.Matches)
	}
	if len(list) > 3 {
		sb.WriteString("\n<b>Onde apanha</b>\n")
		for _, m := range list[max(3, len(list)-2):] {
			fmt.Fprintf(&sb, "%s · %d%% em %d partidas\n", esc(web.MapName(m.Map)), m.Wins*100/m.Matches, m.Matches)
		}
	}
	return sb.String()
}

func duoText(v *stats.View) string {
	var list []stats.Duo
	for _, d := range v.Duos {
		if d.Matches >= 5 {
			list = append(list, d)
		}
	}
	if len(list) == 0 {
		return "Ninguém jogou junto o bastante ainda. Bora fazer party!"
	}
	slices.SortFunc(list, func(a, b stats.Duo) int {
		return cmp.Or(cmp.Compare(b.Wins*a.Matches, a.Wins*b.Matches), cmp.Compare(b.Matches, a.Matches))
	})
	var sb strings.Builder
	sb.WriteString("<b>Duplas que mais ganham juntas</b>\n")
	for i, d := range list[:min(5, len(list))] {
		fmt.Fprintf(&sb, "%d. %s + %s · %d de %d\n", i+1, esc(v.ByID[d.A].Name), esc(v.ByID[d.B].Name), d.Wins, d.Matches)
	}
	return sb.String()
}
