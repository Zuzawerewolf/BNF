package bot

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/allstar"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

const (
	clipBurst       = 5
	clipBurstWindow = 10 * time.Minute
	// clipQuiet é a janela em que o mesmo clipe não gera outra pergunta.
	clipQuiet = 3 * time.Minute
)

// clipGate lembra a pergunta ainda aberta, ou que já foi enviada ou cancelada.
type clipGate struct {
	user  int64
	key   string
	token string
	at    time.Time
	phase byte // a aberta, x cancelada
	priv  bool
	group bool
}

// deliverClip manda o vídeo só no privado de quem abriu o link.
// No grupo não responde: o mesmo link colado lá não vira spam.
func (b *Bot) deliverClip(ctx context.Context, m *Message, arg string) {
	if m == nil || m.Chat.Type != "private" || m.From == nil {
		return
	}
	key := strings.TrimPrefix(arg, "c_")
	if key == arg || key == "" {
		return
	}
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	c, ok := clipByKey(v, key)
	if !ok {
		b.send(ctx, m.Chat.ID, "Não achei esse clipe na matilha.", m.MessageID)
		return
	}
	now := time.Now()
	if token, ok := b.noteClipAsk(m.From.ID, key, now); !ok {
		return
	} else {
		b.sendOut(ctx, m.Chat.ID, Out{
			Text: "Mando o vídeo aqui pra encaminhar, ou mando no grupo?\n" + clipCaption(v, c),
			KB:   clipAskKB(token, false, false),
		}, 0)
	}
}

// noteClipAsk abre uma pergunta por pessoa e clipe. Dentro de clipQuiet não empilha outra.
func (b *Bot) noteClipAsk(user int64, key string, now time.Time) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.clipAsk == nil {
		b.clipAsk = map[int64]map[string]*clipGate{}
		b.clipTok = map[string]*clipGate{}
	}
	by := b.clipAsk[user]
	if by == nil {
		by = map[string]*clipGate{}
		b.clipAsk[user] = by
	}
	if g := by[key]; g != nil && now.Sub(g.at) < clipQuiet {
		return "", false
	} else if g != nil {
		delete(b.clipTok, g.token)
	}
	b.clipSeq++
	g := &clipGate{user: user, key: key, token: strings.ToLower(fmtToken(b.clipSeq)), at: now, phase: 'a'}
	by[key] = g
	b.clipTok[g.token] = g
	return g.token, true
}

func fmtToken(n uint64) string {
	const hex = "0123456789abcdef"
	var buf [16]byte
	i := len(buf)
	for {
		i--
		buf[i] = hex[n&0xf]
		n >>= 4
		if n == 0 || i == 0 {
			break
		}
	}
	return string(buf[i:])
}

func clipAskKB(token string, priv, group bool) Keyboard {
	var row []Button
	if !priv {
		row = append(row, Button{Text: "Manda aqui", Data: "k:" + token})
	}
	if !group {
		row = append(row, Button{Text: "Manda no grupo", Data: "g:" + token})
	}
	if len(row) == 0 {
		return nil
	}
	return Keyboard{row, {{Text: "Não manda", Data: "z:" + token}}}
}

// clipDecide manda o vídeo uma vez por destino. O privado e o grupo não se misturam.
// Cancelar ou um segundo toque no mesmo destino não manda de novo.
func (b *Bot) clipDecide(ctx context.Context, q *CallbackQuery, kind, token string, v *stats.View) string {
	if q == nil || q.Message == nil || q.From == nil || token == "" {
		return ""
	}
	if q.Message.Chat.Type != "private" {
		return ""
	}
	b.mu.Lock()
	g := b.clipTok[token]
	if g == nil || g.user != q.From.ID {
		b.mu.Unlock()
		return ""
	}
	if g.phase == 'x' {
		b.mu.Unlock()
		return "Esse clipe já foi mandado."
	}
	key := g.key
	c, ok := clipByKey(v, key)
	if !ok {
		b.mu.Unlock()
		b.replace(ctx, q.Message, Out{Text: "Não achei esse clipe na matilha."})
		return ""
	}
	switch kind {
	case "z":
		g.phase = 'x'
		g.at = time.Now()
		b.mu.Unlock()
		b.replace(ctx, q.Message, Out{Text: "Beleza, não mando."})
		return ""
	case "k":
		if g.priv {
			b.mu.Unlock()
			return "Já mandei aqui."
		}
		g.priv = true
		g.at = time.Now()
		kb := clipAskKB(g.token, g.priv, g.group)
		b.mu.Unlock()
		b.sendOut(ctx, q.Message.Chat.ID, Out{Text: clipCaption(v, c), Video: c.URL}, 0)
		if kb == nil {
			b.replace(ctx, q.Message, Out{Text: "Mandei. Encaminha essa."})
		} else {
			b.replace(ctx, q.Message, Out{Text: "Mandei aqui. Se quiser, mando no grupo também.\n" + clipCaption(v, c), KB: kb})
		}
		return ""
	case "g":
		if g.group {
			b.mu.Unlock()
			return "Já mandei no grupo."
		}
		var chats []int64
		if b.state != nil {
			for id := range b.state.Chats {
				chats = append(chats, id)
			}
		}
		if len(chats) == 0 {
			b.mu.Unlock()
			return "Ainda não tem grupo. Alguém usa /assinar lá."
		}
		g.group = true
		g.at = time.Now()
		kb := clipAskKB(g.token, g.priv, g.group)
		b.mu.Unlock()
		who := esc(userName(q.From))
		if who == "" {
			who = "Alguém"
		}
		text := clipCaption(v, c) + "\nPedido por " + who
		for _, id := range chats {
			b.sendOut(ctx, id, Out{Text: text, Video: c.URL}, 0)
		}
		if kb == nil {
			b.replace(ctx, q.Message, Out{Text: "Mandei no grupo."})
		} else {
			b.replace(ctx, q.Message, Out{Text: "Mandei no grupo. Quer aqui também?\n" + clipCaption(v, c), KB: kb})
		}
		return ""
	default:
		b.mu.Unlock()
		return ""
	}
}

func (b *Bot) allowClip(user int64, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.clipHits == nil {
		b.clipHits = map[int64][]time.Time{}
	}
	var kept []time.Time
	for _, at := range b.clipHits[user] {
		if now.Sub(at) < clipBurstWindow {
			kept = append(kept, at)
		}
	}
	if len(kept) >= clipBurst {
		b.clipHits[user] = kept
		return false
	}
	b.clipHits[user] = append(kept, now)
	return true
}

// clipCaption é a legenda do vídeo, já em texto. Sem %3A e sem + no lugar de espaço.
func clipCaption(v *stats.View, c allstar.Clip) string {
	return "<b>" + esc(clipName(v, c.SteamID)) + "</b> · " + esc(allstar.CleanTitle(c.Title))
}

func clipByKey(v *stats.View, key string) (allstar.Clip, bool) {
	if v == nil || key == "" {
		return allstar.Clip{}, false
	}
	clips := append([]allstar.Clip{}, v.Clips...)
	if v.Week != nil {
		clips = append(clips, v.Week.Clip)
		clips = append(clips, v.Week.Latest...)
	}
	// Os de quem está fora do ranking estão só no perfil dele, que também tem o botão de mandar.
	for _, p := range v.Players {
		clips = append(clips, p.OwnClips...)
	}
	for _, c := range clips {
		if allstar.ClipKey(c.ID) == key && allstarVideo(c.URL) {
			return c, true
		}
	}
	return allstar.Clip{}, false
}

func allstarVideo(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "allstar.gg" || strings.HasSuffix(h, ".allstar.gg")
}
