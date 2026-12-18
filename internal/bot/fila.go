package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// O /fila mostra, para quem pergunta, as partidas dele na fila do gravador com o tempo
// estimado, as últimas feitas e os últimos clipes. O /gravar pede uma partida antiga pelo
// código dela.

// boardStale é quanto tempo sem notícia do gravador até a bot avisar que ele pode estar fora.
const boardStale = 15 * time.Minute

func short(code string) string {
	if i := strings.LastIndex(code, "-"); i > 0 {
		return "…" + code[i+1:]
	}
	return code
}

func minutes(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m <= 1 {
		return "uns 1 a 2 minutos"
	}
	return fmt.Sprintf("uns %d minutos", m)
}

// queueText monta o /fila de uma pessoa.
func (b *Bot) queueText(steam string, v *stats.View, now time.Time) string {
	var sb strings.Builder
	sb.WriteString("🎬 <b>Seus clipes automáticos</b>\n")
	if b.Codes != nil {
		if c, ok := b.Codes.Get(steam); !ok {
			sb.WriteString("Você ainda não ligou: manda /configurar.\n")
		} else if c.Broken != "" {
			sb.WriteString("⚠️ Parado: a Steam recusou seu código. Manda /configurar de novo.\n")
		}
	}
	st, ok := b.Board.Status()
	switch {
	case !ok:
		sb.WriteString("\nO gravador ainda não deu notícia.\n")
	case now.Sub(st.At) > boardStale:
		sb.WriteString(fmt.Sprintf("\n😴 O gravador não dá notícia desde %s. As partidas ficam guardadas e ele grava quando voltar.\n", st.At.In(brt).Format("02/01 15:04")))
	case st.Busy != "":
		sb.WriteString("\n⏸️ A máquina do gravador está em uso agora. Ele grava assim que ela ficar livre (pelo menos 10 minutos parada).\n")
	case st.Current != "":
		sb.WriteString("\n🔴 Gravando agora.\n")
	default:
		sb.WriteString("\n🟢 Gravador livre.\n")
	}

	var mine []string
	for i, j := range st.Queue {
		if j.Steam64 != steam {
			continue
		}
		_, eta, _ := st.Wait(j.Code)
		where := fmt.Sprintf("%dª da fila", i+1)
		if i == 0 && st.Current == j.Code {
			where = "gravando agora"
		}
		line := fmt.Sprintf("• Partida %s: %s, pronta em %s", short(j.Code), where, minutes(eta))
		if st.Busy != "" {
			line = fmt.Sprintf("• Partida %s: %s, esperando a máquina", short(j.Code), where)
		}
		if j.Tries > 0 {
			line += fmt.Sprintf(" (tentativa %d)", j.Tries+1)
		}
		mine = append(mine, line)
	}
	for _, r := range b.Board.Requests() {
		if r.Steam64 == steam {
			mine = append(mine, fmt.Sprintf("• Partida %s: pedida, entra na fila em até 2 minutos", short(r.Code)))
		}
	}
	if len(mine) > 0 {
		sb.WriteString("\n<b>Na fila</b>\n" + strings.Join(mine, "\n") + "\n")
	} else if ok {
		sb.WriteString(fmt.Sprintf("\nNenhuma partida sua na fila (%d na fila no total).\n", len(st.Queue)))
	}

	var done []string
	for _, j := range st.History {
		if j.Steam64 != steam || len(done) >= 5 {
			continue
		}
		what := fmt.Sprintf("%d %s", j.Clips, map[bool]string{true: "clipe", false: "clipes"}[j.Clips == 1])
		switch {
		case j.Failed:
			what = "não deu para gravar"
		case j.Clips == 0:
			what = "sem lance bom o bastante"
		}
		done = append(done, fmt.Sprintf("• %s, partida %s: %s", j.At.In(brt).Format("02/01 15:04"), short(j.Code), what))
	}
	if len(done) > 0 {
		sb.WriteString("\n<b>Últimas feitas</b>\n" + strings.Join(done, "\n") + "\n")
	}

	if b.Subs != nil {
		var clips []string
		for _, c := range b.Subs.List() {
			if !c.Auto() || c.SteamID != steam || len(clips) >= 5 {
				continue
			}
			link := strings.TrimRight(b.Site, "/") + "/clips#m-" + c.ID
			clips = append(clips, fmt.Sprintf("• <a href=\"%s\">%s</a>", link, esc(c.Title)))
		}
		if len(clips) > 0 {
			sb.WriteString("\n<b>Seus últimos clipes</b>\n" + strings.Join(clips, "\n") + "\n")
		}
	}
	sb.WriteString(fmt.Sprintf("\nCada partida leva %s em média, depois que a demo sai. Pra pedir uma partida antiga: <code>/gravar CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>", minutes(st.Avg())))
	return sb.String()
}

func (b *Bot) cmdFila(ctx context.Context, m *Message, v *stats.View) {
	if b.Board == nil {
		b.send(ctx, m.Chat.ID, "O gravador de clipes ainda não está ligado.", 0)
		return
	}
	steam := b.linkedSteam(m.From, v)
	if steam == "" {
		b.send(ctx, m.Chat.ID, "Primeiro preciso saber quem você é na matilha: manda <code>/eusou seu nick</code>.", 0)
		return
	}
	b.send(ctx, m.Chat.ID, b.queueText(steam, v, time.Now()), 0)
}

// cmdGravar pede uma partida pelo código dela. Serve para partida antiga, de antes do
// /configurar, ou de quem não quer ligar o automático.
func (b *Bot) cmdGravar(ctx context.Context, m *Message, arg string, v *stats.View) {
	reply := func(text string) { b.send(ctx, m.Chat.ID, text, 0) }
	if b.Board == nil {
		reply("O gravador de clipes ainda não está ligado.")
		return
	}
	steam := b.linkedSteam(m.From, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		reply("Primeiro preciso saber quem você é na matilha: manda <code>/eusou seu nick</code>.")
		return
	}
	code := shareIn.FindString(arg)
	if code == "" {
		reply("Manda o código da partida junto: <code>/gravar CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>. Ele está no link de compartilhar a partida (<code>steam://rungame/730/…/+csgo_download_match CSGO-…</code>) ou na <a href=\"" + steamCodesURL + "\">página da Steam</a>, para a mais recente.")
		return
	}
	b.requestMatch(ctx, m, steam, code)
}

func (b *Bot) requestMatch(ctx context.Context, m *Message, steam, code string) {
	reply := func(text string) { b.send(ctx, m.Chat.ID, text, 0) }
	added, err := b.Board.Request(steam, code, time.Now())
	switch {
	case errors.Is(err, clipper.ErrDone):
		reply("Essa partida já foi gravada. Manda /fila para ver os clipes.")
	case errors.Is(err, clipper.ErrTooMany):
		reply(fmt.Sprintf("Você já tem %d partidas pedidas esperando. Espera essas saírem e pede de novo.", clipper.MaxRequests))
	case err != nil:
		reply("Não consegui anotar agora. Tenta de novo daqui a pouco.")
	case !added:
		reply("Essa partida já está na fila. Manda /fila para ver quanto falta.")
	default:
		st, _ := b.Board.Status()
		eta := time.Duration(len(st.Queue)+1) * st.Avg()
		reply(fmt.Sprintf("📥 Anotei a partida %s. Ela entra na fila em até 2 minutos; com %d na frente, o clipe chega aqui em %s (se a demo ainda existir: a Valve apaga depois de umas semanas). Pra acompanhar: /fila", short(code), len(st.Queue), minutes(eta)))
	}
}
