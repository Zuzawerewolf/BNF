package bot

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/mix"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	"github.com/Zuzawerewolf/BNF/internal/web"
)

// hourGap é o tempo mínimo entre dois Sugerir horário pelo botão no mesmo chat.
const hourGap = 2 * time.Minute

// hourNames é quantos nomes cada horário mostra no grupo; o resto vira "e mais N".
const hourNames = 12

// hourButton é o botão Sugerir horário; id "-" é o da ajuda, sem mix.
func hourButton(id string) Button {
	return Button{Text: "Sugerir horário", Data: "m:" + id + ":hr"}
}

func isHourWord(w string) bool {
	switch strings.ToLower(w) {
	case "horario", "horário", "hora", "quando":
		return true
	}
	return false
}

// hourText é a resposta do Sugerir horário: até três horários dos próximos 7 dias,
// quem costuma estar jogando e, com mix aberto no chat, quem já está na lista (em negrito).
func (b *Bot) hourText(v *stats.View, chat int64, now time.Time) string {
	in := map[string]bool{}
	var open *mix.Mix
	if b.Mixes != nil {
		if cur, ok := b.Mixes.Active(chat, now); ok && cur.State == mix.StateOpen {
			open = &cur
			for _, p := range cur.Players {
				in[p.Steam] = p.Steam != ""
			}
		}
	}
	slots := stats.MixTimes(v, now)
	var sb strings.Builder
	sb.WriteString("<b>Sugerir horário pro Mix</b>\n")
	sb.WriteString("Estimativa nossa pelo horário das partidas das últimas 8 semanas, não é agenda.\n")
	if len(slots) == 0 {
		sb.WriteString("\nAinda não tem partida recente o bastante pra sugerir um horário.")
		return sb.String()
	}
	if open != nil {
		sb.WriteString("Em negrito, quem já está na lista.\n")
	}
	for i, s := range slots {
		fmt.Fprintf(&sb, "\n<b>%d. %s</b> · %d %s", i+1, esc(web.MixTimeLabel(s.At, now)), len(s.Players), plural(len(s.Players), "provável", "prováveis"))
		if s.Missing > 0 {
			fmt.Fprintf(&sb, ", %s %d pro 5x5", plural(s.Missing, "falta", "faltam"), s.Missing)
		} else {
			sb.WriteString(", fecha o 5x5")
		}
		var names []string
		for j, l := range s.Players {
			if j == hourNames {
				names = append(names, fmt.Sprintf("e mais %d", len(s.Players)-hourNames))
				break
			}
			n := fmt.Sprintf("%s %d%%", esc(l.P.Name), int(math.Round(l.Chance*100)))
			if in[l.P.ID] {
				n = "<b>" + n + "</b>"
			}
			names = append(names, n)
		}
		sb.WriteString("\n" + strings.Join(names, ", ") + "\n")
	}
	// /mix só entende hoje e amanhã; para outro dia, não tem comando pronto.
	if l := web.MixTimeLabel(slots[0].At, now); open == nil && (strings.HasPrefix(l, "hoje") || strings.HasPrefix(l, "amanhã")) {
		day, _, _ := strings.Cut(l, " ")
		fmt.Fprintf(&sb, "\nPra marcar o primeiro: <code>/mix %s %dh</code>", day, slots[0].At.In(brt).Hour())
	}
	return sb.String()
}

// sendHours manda o Sugerir horário no chat. Em grupo (limit), manda no máximo uma
// vez a cada hourGap; a hora só fica gravada se o envio deu certo.
func (b *Bot) sendHours(ctx context.Context, chat, reply int64, v *stats.View, now time.Time, limit bool) (sent, recent bool) {
	if last, ok := b.hourAsk.Load(chat); limit && ok && now.Sub(last.(time.Time)) < hourGap {
		return false, true
	}
	if b.sendOutID(ctx, chat, Out{Text: b.hourText(v, chat, now)}, reply) == 0 {
		return false, false
	}
	if limit {
		b.hourAsk.Store(chat, now)
	}
	return true, false
}

// hourClick responde ao botão Sugerir horário no chat do botão.
func (b *Bot) hourClick(ctx context.Context, q *CallbackQuery, v *stats.View, now time.Time) string {
	if q.Message == nil {
		return ""
	}
	switch sent, recent := b.sendHours(ctx, q.Message.Chat.ID, q.Message.MessageID, v, now, q.Message.Chat.Type != "private"); {
	case recent:
		return "Acabei de mandar os horários, olha logo acima."
	case !sent:
		return "Não consegui mandar os horários agora. Tenta de novo daqui a pouco."
	}
	return "Mandei os horários"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
