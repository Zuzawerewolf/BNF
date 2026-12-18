package bot

import (
	"context"
	"regexp"
	"strings"
	"time"
)

// O grupo é um fórum. Quase todo aviso automático vai para um tópico só (a Central do
// Abalo); o tópico geral fica com o clip da semana, as jogadas insanas, o chamado de
// mix e o fechamento do mês. De madrugada, o tópico geral não recebe nada: o que
// sair nesse horário espera a manhã.

// Dest é um tópico de um grupo. Thread 0 é o tópico geral.
type Dest struct {
	Chat   int64 `json:"chat"`
	Thread int64 `json:"thread,omitempty"`
}

// heldOut é um aviso do tópico geral guardado durante a madrugada.
type heldOut struct {
	Chat int64 `json:"chat"`
	Out  Out   `json:"out"`
	At   int64 `json:"at"`
}

// heldMax é quanto um aviso guardado pode esperar; depois disso, perdeu a graça.
const heldMax = 12 * time.Hour

type threadKey struct{}

// WithThread faz os envios desse contexto saírem no tópico id. Zero volta ao geral.
func WithThread(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, threadKey{}, id)
}

// topicCtx põe no contexto o tópico de onde veio a mensagem, para a resposta sair nele.
func topicCtx(ctx context.Context, m *Message) context.Context {
	if m == nil || m.Chat.ID >= 0 || !m.IsTopic || m.ThreadID == 0 {
		return ctx
	}
	return WithThread(ctx, m.ThreadID)
}

func threadOf(ctx context.Context) int64 {
	id, _ := ctx.Value(threadKey{}).(int64)
	return id
}

// quiet diz se é madrugada no horário de Brasília. QuietFrom igual a QuietTo desliga.
func (b *Bot) quiet(now time.Time) bool {
	if b.QuietFrom == b.QuietTo {
		return false
	}
	h := now.In(brt).Hour()
	if b.QuietFrom < b.QuietTo {
		return h >= b.QuietFrom && h < b.QuietTo
	}
	return h >= b.QuietFrom || h < b.QuietTo
}

// feed é para onde vão os avisos comuns: o tópico da Central do Abalo, se foi
// escolhido, mais os chats assinados que não são aquele grupo (privados).
func (b *Bot) feed(ctx context.Context, chats []int64) (context.Context, []int64) {
	b.mu.Lock()
	a := b.state.Abalo
	b.mu.Unlock()
	if a == nil {
		return ctx, chats
	}
	out := []int64{a.Chat}
	for _, id := range chats {
		if id != a.Chat && id > 0 {
			out = append(out, id)
		}
	}
	return WithThread(ctx, a.Thread), out
}

// postMain manda no tópico geral, ou guarda para de manhã se for madrugada.
func (b *Bot) postMain(ctx context.Context, chat int64, o Out, now time.Time) {
	if chat < 0 && b.quiet(now) {
		b.mu.Lock()
		b.state.Held = append(b.state.Held, heldOut{Chat: chat, Out: o, At: now.Unix()})
		b.saveState()
		b.mu.Unlock()
		return
	}
	b.sendOut(WithThread(ctx, 0), chat, o, 0)
}

// flushHeld manda o que ficou guardado de madrugada, na ordem em que chegou.
func (b *Bot) flushHeld(ctx context.Context, now time.Time) {
	if b.quiet(now) {
		return
	}
	b.mu.Lock()
	held := b.state.Held
	b.state.Held = nil
	if len(held) > 0 {
		b.saveState()
	}
	b.mu.Unlock()
	for _, h := range held {
		if now.Sub(time.Unix(h.At, 0)) > heldMax {
			continue
		}
		b.sendOut(WithThread(ctx, 0), h.Chat, h.Out, 0)
	}
}

var (
	bigClutch = regexp.MustCompile(`(?i)\b1v[345]\b`)
	aceWord   = regexp.MustCompile(`(?i)\b(ace|5k)\b`)
)

// insana diz se a jogada merece o tópico geral: ace, clutch contra 3 ou mais, ou nota alta.
func insana(title string, play float64) bool {
	return aceWord.MatchString(title) || bigClutch.MatchString(title) || play >= 200
}

// cmdAbalo escolhe o tópico dos avisos. Só admin, mandado dentro do tópico.
func (b *Bot) cmdAbalo(ctx context.Context, m *Message, arg string) {
	if m.From == nil || !b.Admins[m.From.ID] || m.Chat.ID >= 0 {
		return
	}
	if strings.EqualFold(strings.TrimSpace(arg), "desligar") {
		b.mu.Lock()
		b.state.Abalo = nil
		b.saveState()
		b.mu.Unlock()
		b.send(ctx, m.Chat.ID, "Pronto. Os avisos voltam para o tópico geral.", m.MessageID)
		return
	}
	if !m.IsTopic || m.ThreadID == 0 {
		b.send(ctx, m.Chat.ID, "Manda /abalo dentro do tópico que vai receber os avisos.", m.MessageID)
		return
	}
	b.mu.Lock()
	b.state.Abalo = &Dest{Chat: m.Chat.ID, Thread: m.ThreadID}
	b.state.Chats[m.Chat.ID] = m.Chat.Title
	b.saveState()
	b.mu.Unlock()
	b.send(ctx, m.Chat.ID, "Fechado. Daqui pra frente as partidas, rankings, bans e quem está jogando saem aqui. No geral ficam o clip da semana, as jogadas insanas, o chamado de mix e o fechamento do mês. De madrugada o geral fica quieto.", m.MessageID)
}
