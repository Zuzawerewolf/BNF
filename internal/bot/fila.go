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

// O /fila mostra a fila inteira do gravador, de todo mundo, com o tempo estimado (as partidas
// de quem pergunta ficam marcadas), e as últimas feitas e os últimos clipes de quem pergunta. O /gravar pede uma partida antiga pelo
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
	sb.WriteString("🎬 <b>Fila do gravador</b>\n")
	if steam == "" {
		sb.WriteString("Pra ver os seus e ligar o automático: <code>/eusou seu nick</code>.\n")
	} else if b.Codes != nil {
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

	// A fila inteira, de todo mundo, na ordem; as partidas de quem perguntou ficam marcadas.
	who := func(id string) string {
		if v != nil && v.ByID[id] != nil && v.ByID[id].Name != "" {
			return v.ByID[id].Name
		}
		return "alguém da matilha"
	}
	var mine []string
	for i, j := range st.Queue {
		_, eta, _ := st.Wait(j.Code)
		where := fmt.Sprintf("%dª da fila", i+1)
		if i == 0 && st.Current == j.Code {
			where = "gravando agora"
		}
		owner := esc(who(j.Steam64))
		if j.Steam64 == steam {
			owner = "<b>sua</b>"
		}
		line := fmt.Sprintf("• Partida %s (%s): %s, pronta em %s", short(j.Code), owner, where, minutes(eta))
		if st.Busy != "" {
			line = fmt.Sprintf("• Partida %s (%s): %s, esperando a máquina", short(j.Code), owner, where)
		}
		if j.Tries > 0 {
			line += fmt.Sprintf(" (tentativa %d)", j.Tries+1)
		}
		mine = append(mine, line)
	}
	for _, r := range b.Board.Requests() {
		owner := esc(who(r.Steam64))
		if r.Steam64 == steam {
			owner = "<b>sua</b>"
		}
		mine = append(mine, fmt.Sprintf("• Partida %s (%s): pedida, entra na fila em até 2 minutos", short(r.Code), owner))
	}
	if len(mine) > 0 {
		sb.WriteString(fmt.Sprintf("\n<b>Na fila (%d)</b>\n", len(mine)) + strings.Join(mine, "\n") + "\n")
	} else if ok {
		sb.WriteString("\nA fila está vazia.\n")
	}

	var done []string
	for _, j := range st.History {
		if steam == "" || j.Steam64 != steam || len(done) >= 5 {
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
			if steam == "" || !c.Auto() || c.SteamID != steam || len(clips) >= 5 {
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
	// Sem /eusou ainda mostra a fila de todo mundo; só os dados pessoais ficam de fora.
	steam := b.linkedSteam(m.From, v)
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
	b.send(ctx, m.Chat.ID, b.requestText(steam, code), 0)
}

// requestText pede a partida ao gravador e devolve a resposta.
func (b *Bot) requestText(steam, code string) string {
	added, err := b.Board.Request(steam, code, time.Now())
	switch {
	case errors.Is(err, clipper.ErrDone):
		return "Essa partida já foi gravada. Manda /fila para ver os clipes."
	case errors.Is(err, clipper.ErrTooMany):
		return fmt.Sprintf("Você já tem %d partidas pedidas esperando. Espera essas saírem e pede de novo.", clipper.MaxRequests)
	case err != nil:
		return "Não consegui anotar agora. Tenta de novo daqui a pouco."
	case !added:
		return "Essa partida já está na fila. Manda /fila para ver quanto falta."
	default:
		st, _ := b.Board.Status()
		eta := time.Duration(len(st.Queue)+1) * st.Avg()
		return fmt.Sprintf("📥 Anotei a partida %s. Ela entra na fila em até 2 minutos; com %d na frente, o clipe chega aqui em %s (se a demo ainda existir: a Valve apaga depois de umas semanas). Pra acompanhar: /fila", short(code), len(st.Queue), minutes(eta))
	}
}
