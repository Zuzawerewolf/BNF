package bot

import (
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/party"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

type State struct {
	Offset     int64             `json:"offset"`
	Chats      map[int64]string  `json:"chats"`
	Leaders    map[string]string `json:"leaders"`
	Premier    map[string]int    `json:"premier"`
	Podium     []string          `json:"podium"`
	Announced  map[string]int64  `json:"announced"`
	Ready      bool              `json:"ready"`
	WeekKey    string            `json:"week_key,omitempty"`
	WeekClip   string            `json:"week_clip,omitempty"`
	WeekSeen   []string          `json:"week_seen,omitempty"`
	ClipVideos bool              `json:"clip_videos,omitempty"`
	TeamInvite bool              `json:"team_invite,omitempty"`
	// MonthlyOn liga o fechamento do mês; MonthlyKey é o último mês em que ele saiu.
	MonthlyOn  bool   `json:"monthly_on,omitempty"`
	MonthlyKey string `json:"monthly_key,omitempty"`
	// Links liga o id do Telegram (em texto) ao steam64 de quem mandou /eusou.
	Links map[string]string `json:"links,omitempty"`
	// Atos é o id do Telegram de quem a bot já viu no grupo, por steam64.
	Atos map[string]ato `json:"atos,omitempty"`
	// AtosAt é a última vez que a bot conferiu quem ainda está no grupo.
	AtosAt int64 `json:"atos_at,omitempty"`
	// Jogadas guarda a mensagem do aviso no grupo, para o clipe responder nela quando sair.
	Jogadas map[string]jogadaPost `json:"jogadas,omitempty"`
	// Online é quem estava no CS2 quando saiu o último aviso de "jogando agora".
	// Fica preenchido enquanto a sessão dura, para o aviso sair uma vez só.
	Online   []string `json:"online,omitempty"`
	OnlineAt int64    `json:"online_at,omitempty"`
	// Abalo é o tópico que recebe os avisos comuns. Vazio, tudo sai no geral.
	Abalo *Dest `json:"abalo,omitempty"`
	// Held são os avisos do geral guardados durante a madrugada.
	Held []heldOut `json:"held,omitempty"`
	// Discord é o canal do servidor do Discord que recebe os clipes e os avisos, e quem lá
	// disse quem é na matilha.
	Discord *DiscordState `json:"discord,omitempty"`
}

// DiscordState é o que a bot guarda do Discord.
type DiscordState struct {
	Channel string `json:"channel,omitempty"`
	// Links liga o id do Discord ao steam64 de quem mandou /eusou lá.
	Links map[string]string `json:"links,omitempty"`
	// Backfill diz que o canal já recebeu a leva de estreia (os últimos clipes do gravador e o
	// clip da semana).
	Backfill bool `json:"backfill,omitempty"`
	// BackfillV é a versão da estreia que o canal já recebeu (backfillVersion).
	BackfillV int `json:"backfill_v,omitempty"`
	// Avatar é a versão do logo que já virou a foto da bot (avatarKey).
	Avatar string `json:"avatar,omitempty"`
	// Subs são os outros canais que pediram os avisos com /assinar.
	Subs []string `json:"subs,omitempty"`
	// Mixes e Cases guardam o cartão de cada mix e de cada caso do Overwatch no Discord, para
	// atualizar no lugar.
	Mixes map[string]DiscordMsg `json:"mixes,omitempty"`
	Cases map[string]DiscordMsg `json:"cases,omitempty"`
}

// DiscordMsg é uma mensagem no Discord.
type DiscordMsg struct {
	Channel string `json:"channel"`
	Msg     string `json:"msg,omitempty"`
}

// jogadaPost é o aviso de uma partida e o clipe que já foi respondido nele.
type jogadaPost struct {
	At   int64            `json:"at,omitempty"`
	Msgs map[string]int64 `json:"msgs,omitempty"`
	Clip string           `json:"clip,omitempty"`
	Play float64          `json:"play,omitempty"`
	// Main é o clipe que já foi para o tópico geral por ser jogada insana.
	Main string `json:"main,omitempty"`
}

func NewState() *State {
	return &State{Chats: map[int64]string{}, Leaders: map[string]string{}, Premier: map[string]int{}, Announced: map[string]int64{}, Links: map[string]string{}, Atos: map[string]ato{}}
}

const (
	eventWindow    = 24 * time.Hour
	leaderCooldown = 12 * time.Hour
	keepKeys       = 10 * 24 * time.Hour
)

// watchedLeaders são os rankings cuja troca de líder vira aviso no grupo. Só a Nota do Grupo
// (o ranking do BNF): as trocas nos rankings do Leetify (Aim, HS, flash...) eram barulho demais.
var watchedLeaders = []string{"nota"}

type Event struct {
	Key  string
	Text string
	// Prio menor sai primeiro quando há mais eventos que o limite da mensagem.
	Prio int
	// Photo é a foto da Steam de quem protagoniza o aviso.
	Photo string
	// Video é a URL do melhor clipe. Sai depois do aviso, como resposta à mensagem.
	Video string
	// ClipID e ClipPlay identificam a jogada já classificada, para não mandar de novo.
	ClipID    string
	ClipPlay  float64
	ClipTitle string
	// ClipSteam é de quem é a jogada, para marcar a pessoa.
	ClipSteam string
	// URL é o link do botão, quando o aviso tem uma página certa. Vazio abre o site.
	URL string
	// Bare diz que o aviso vai só com o texto: sem foto, sem botões, sem vídeo e sem marcar
	// ninguém. É o aviso de partida com cheater detectado (cheaterNotice).
	Bare bool
}

func (s *State) seen(key string, now time.Time, cooldown time.Duration) bool {
	t, ok := s.Announced[key]
	return ok && (cooldown == 0 || now.Sub(time.Unix(t, 0)) < cooldown)
}

func (s *State) mark(key string, now time.Time) { s.Announced[key] = now.Unix() }

func (s *State) prune(now time.Time) {
	for k, t := range s.Announced {
		if now.Sub(time.Unix(t, 0)) > keepKeys {
			delete(s.Announced, k)
		}
	}
	for id, j := range s.Jogadas {
		if j.At > 0 && now.Sub(time.Unix(j.At, 0)) > keepKeys {
			delete(s.Jogadas, id)
		}
	}
}

// Diff compara a visão nova com o que já foi anunciado e devolve o que vale aviso.
// Na primeira vez só registra o estado, para não despejar o histórico inteiro no grupo.
// O limiar de fábrica é 2 pessoas da matilha.
func Diff(v *stats.View, s *State, now time.Time, site string) []Event {
	return DiffCom(v, s, now, site, party.Padrao())
}

// DiffCom é o Diff com a config que a página da VPN gravou.
func DiffCom(v *stats.View, s *State, now time.Time, site string, cfg party.Config) []Event {
	var out []Event
	link := func(p *stats.Player) string {
		return fmt.Sprintf(` <a href="%s/player/%s">ver</a>`, site, p.ID)
	}
	var who *stats.Player
	emit := func(key string, prio int, text string, cooldown time.Duration) {
		if s.seen(key, now, cooldown) {
			return
		}
		s.mark(key, now)
		if s.Ready {
			e := Event{Key: key, Text: text, Prio: prio}
			if who != nil {
				e.Photo = who.AvatarFull
			}
			out = append(out, e)
		}
	}

	for _, id := range watchedLeaders {
		r := v.Ranking(id)
		if r == nil || len(r.Entries) == 0 {
			continue
		}
		lead := v.ByID[r.Entries[0].ID]
		prev := s.Leaders[id]
		s.Leaders[id] = lead.ID
		if prev == "" || prev == lead.ID || v.ByID[prev] == nil {
			continue
		}
		key := "lead:" + id + ":" + lead.ID
		var text string
		lb, pb := "<b>"+esc(lead.Name)+"</b>", "<b>"+esc(v.ByID[prev].Name)+"</b>"
		switch id {
		case "nota":
			text = fmt.Sprintf("Mudança de alfa: %s passou %s e assumiu o topo da Nota do Grupo.", lb, pb)
		case "aim":
			text = fmt.Sprintf("%s passou %s e agora tem o maior Aim da matilha.", lb, pb)
		case "premier":
			text = fmt.Sprintf("%s passou %s e tem o Premier mais alto da matilha (%s).", lb, pb, web.FormatValue(r.Entries[0].Value, stats.UnitPremier, 0))
		case "flash_friend":
			text = fmt.Sprintf("%s passou %s em Teammates Flashed per Flashbang.", lb, pb)
		default:
			def := stats.RankingByID(id)
			text = fmt.Sprintf("Novo topo em %s: %s passou %s.", esc(def.Title), lb, pb)
		}
		who = lead
		emit(key, 2, text+link(lead), leaderCooldown)
	}

	// Marco de Premier e sequência só para quem está no ranking: quem está fora dele não vira aviso.
	for _, p := range v.Ranked() {
		who = p
		if pr := p.Profile.Ranks.Premier; pr != nil && !math.IsNaN(*pr) {
			cur := int(*pr)
			if old, ok := s.Premier[p.ID]; ok && cur/1000 > old/1000 && cur >= 5000 {
				mark := (cur / 1000) * 1000
				key := fmt.Sprintf("prem:%s:%d", p.ID, mark)
				emit(key, 3, fill(phrase("premier_up", key), p.Name, "", web.FormatValue(float64(mark), stats.UnitPremier, 0))+link(p), 3*24*time.Hour)
			}
			s.Premier[p.ID] = cur
		}

		if len(p.Profile.RecentMatches) > 0 {
			last := latestMatchID(p)
			switch n := p.Streak; {
			case n >= 5 && (n == 5 || n == 7 || n%5 == 0):
				key := fmt.Sprintf("ws:%s:%d:%s", p.ID, n, last)
				emit(key, 3, fill(phrase("win_streak", key), p.Name, "", fmt.Sprint(n))+link(p), 0)
			case n <= -5 && (n == -5 || n == -7 || n%5 == 0):
				key := fmt.Sprintf("ls:%s:%d:%s", p.ID, -n, last)
				emit(key, 4, fill(phrase("loss_streak", key), p.Name, "", fmt.Sprint(-n))+link(p), 0)
			}
		}
	}

	if r := v.Ranking("nota"); r != nil && len(r.Entries) >= 3 {
		cur := []string{r.Entries[0].ID, r.Entries[1].ID, r.Entries[2].ID}
		if s.Podium != nil {
			for _, id := range cur {
				if !contains(s.Podium, id) && id != r.Entries[0].ID {
					who = v.ByID[id]
					key := "podium:" + id
					emit(key, 3, fill(phrase("podium", key), v.ByID[id].Name, "", "")+link(v.ByID[id]), 24*time.Hour)
				}
			}
		}
		s.Podium = cur
	}

	// party é o aviso da partida da matilha. Sai uma vez por partida; numa partida com cheater
	// o texto já diz isso (partyText). Com cheater detectado, o aviso é só o cheaterNotice.
	party := func(it stats.FeedItem) {
		if len(it.Players) < cfg.AutoMin() {
			return
		}
		// Espera a detecção de cheater ter o que precisa, para o aviso não sair limpo e com
		// destaques numa partida que vai sair da conta. Não marca como anunciado: tenta de novo.
		if now.Sub(it.At) < partyHold && detectionPending(v, it.MatchID) {
			return
		}
		who = v.ByID[it.Players[0].ID]
		if top, ok := melhorLinha(linhasDaMatilha(v, it)); ok {
			if p := v.ByID[top.id]; p != nil {
				who = p
			}
		}
		key := "party:" + it.MatchID + ":" + fmt.Sprint(it.MyScore)
		emit(key, 2, partyText(v, it, site, cfg.Destaques), 0)
		if len(out) > 0 && out[len(out)-1].Key == key {
			if mi := v.Matches[it.MatchID]; mi.Out() {
				// Só os nomes e a frase: sem foto, botão, link nem a jogada da partida.
				e := &out[len(out)-1]
				e.Photo, e.Bare = "", true
				return
			}
			if it.MatchID != "" {
				out[len(out)-1].URL = strings.TrimRight(site, "/") + "/partida/" + url.PathEscape(it.MatchID)
			}
			if c, ok := clipDaPartida(v, it); ok {
				marcarJogada(&out[len(out)-1], c)
			}
		}
	}

	for _, it := range v.Feed {
		if now.Sub(it.At) > eventWindow {
			break
		}
		for _, fp := range it.Players {
			p := v.ByID[fp.ID]
			who = p
			if fp.Multi5k > 0 {
				key := "ace:" + it.MatchID + ":" + fp.ID
				emit(key, 1, fill(phrase("ace", key), p.Name, web.MapName(it.Map), "")+link(p), 0)
			} else if fp.Kills >= 30 {
				key := "bomb:" + it.MatchID + ":" + fp.ID
				emit(key, 2, fill(phrase("bomb", key), p.Name, web.MapName(it.Map), fmt.Sprint(fp.Kills))+link(p), 0)
			}
		}
		party(it)
	}
	// Partida com cheater saiu do Feed, mas o aviso sai igual, dizendo que teve cheater.
	// Ace e 30 kills de partida fora da conta não viram aviso.
	for _, it := range v.OutFeed {
		if now.Sub(it.At) > eventWindow {
			break
		}
		party(it)
	}

	s.prune(now)
	s.Ready = true
	return out
}

func partyText(v *stats.View, it stats.FeedItem, site string, destaques bool) string {
	mi := v.Matches[it.MatchID]
	if mi.Out() {
		// Partida com cheater, detectado ou marcado à mão: o aviso é só quem foi pego (quando se
		// sabe) e que a partida não valeu. Nada além disso.
		return cheaterNotice(mi)
	}
	names := make([]string, 0, len(it.Players))
	for _, fp := range it.Players {
		names = append(names, "<b>"+esc(v.ByID[fp.ID].Name)+"</b>")
	}
	who := strings.Join(names[:len(names)-1], ", ") + " e " + names[len(names)-1]
	top, ok := melhorLinha(linhasDaMatilha(v, it))
	if !ok {
		p := v.ByID[it.Players[0].ID]
		top = linha{nome: p.Name, kills: it.Players[0].Kills, deaths: it.Players[0].Deaths}
	}
	bottom, ok := piorLinha(linhasDaMatilha(v, it))
	if !ok {
		bottom = top
	}
	line := strings.NewReplacer(
		"{who}", who,
		"{map}", esc(web.MapName(it.Map)),
		"{score}", fmt.Sprintf("%d a %d", it.MyScore, it.TheirScore),
		"{top}", fmt.Sprintf("<b>%s</b> (%d/%d)", esc(top.nome), top.kills, top.deaths),
		"{bottom}", "<b>"+esc(bottom.nome)+"</b>",
	).Replace(phrase(partyRule(it.Outcome, it.MyScore, it.TheirScore), it.MatchID))
	if destaques {
		if extra := textoDestaque(v, it); extra != "" {
			line += "\n" + extra
		}
	}
	kd := make([]string, 0, len(it.Players))
	for _, fp := range it.Players {
		kd = append(kd, fmt.Sprintf("%s %d/%d", esc(v.ByID[fp.ID].Name), fp.Kills, fp.Deaths))
	}
	line += "\n" + strings.Join(kd, " · ")
	if it.MatchID != "" {
		line += fmt.Sprintf("\n<a href=\"%s/partida/%s\">Ver a partida</a> · <a href=\"https://leetify.com/app/match-details/%s\">Leetify</a>", site, url.PathEscape(it.MatchID), url.PathEscape(it.MatchID))
	}
	return line
}

// partyRule escolhe o tom da frase pelo placar: atropelo (7+ rounds), no detalhe
// (até 2), overtime ou normal. Derrota não sai feliz.
func partyRule(outcome string, mine, theirs int) string {
	base := "tie"
	switch outcome {
	case "win":
		base = "win"
	case "loss":
		base = "loss"
	default:
		return base
	}
	diff := mine - theirs
	if diff < 0 {
		diff = -diff
	}
	switch {
	case mine+theirs > 24:
		return base + "_ot"
	case diff >= 7:
		return base + "_big"
	case diff <= 2:
		return base + "_close"
	}
	return base
}

// piorLinha é quem fez menos na partida (menos kills, mais mortes), para a zoeira do atropelo.
func piorLinha(xs []linha) (linha, bool) {
	if len(xs) < 2 {
		return linha{}, false
	}
	w := xs[0]
	for _, x := range xs[1:] {
		if x.kills-x.deaths < w.kills-w.deaths || (x.kills-x.deaths == w.kills-w.deaths && x.nome < w.nome) {
			w = x
		}
	}
	return w, true
}

// partyHold é o máximo que o aviso da partida espera a partida completa e a nota de Aim dos
// adversários. Passado isso, o aviso sai do jeito que estiver.
const partyHold = 30 * time.Minute

// detectionPending diz que a detecção de cheater ainda não tem tudo: falta a partida completa ou
// a leitura do perfil de algum adversário da matilha (store.CheatPool).
func detectionPending(v *stats.View, id string) bool {
	return stats.DetectionPending(v, v.Boards, id)
}

func latestMatchID(p *stats.Player) string {
	best := p.Profile.RecentMatches[0]
	for _, m := range p.Profile.RecentMatches {
		if m.FinishedAt > best.FinishedAt {
			best = m
		}
	}
	return best.ID
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
