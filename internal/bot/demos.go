package bot

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// /demos guarda os códigos que o gravador de clipes precisa para achar as partidas de alguém:
// o código de autenticação do histórico de partidas e o código da última partida. Só no
// privado e só de quem é da matilha. A mensagem com o código é apagada depois de lida.

const steamCodesURL = "https://help.steampowered.com/pt-br/wizard/HelpWithGameIssue/?appid=730&issueid=128"

func demosHelp(status string) string {
	return "<b>Clipes automáticos das suas partidas</b>\n" +
		"Com isso, quando uma partida sua acaba, o gravador da BNF baixa a demo, acha os seus melhores lances, grava no CS2 e põe o clipe no site, sem Allstar.\n\n" +
		"1. Abre <a href=\"" + steamCodesURL + "\">essa página da Steam</a> (Histórico de partidas do CS2).\n" +
		"2. Cria o <b>código de autenticação</b> (formato AAAA-AAAAA-AAAA) e copia também o <b>código da partida mais recente</b> (CSGO-...).\n" +
		"3. Manda aqui: <code>/demos AAAA-AAAAA-AAAA CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>\n\n" +
		"O código só deixa ver o seu histórico de partidas (não mexe na conta). Fica guardado fora do site e eu apago a sua mensagem. Pra parar: <code>/demos parar</code>" +
		status
}

func (b *Bot) cmdDemos(ctx context.Context, m *Message, arg string, v *stats.View) {
	reply := func(text string) { b.send(ctx, m.Chat.ID, text, 0) }
	if b.Codes == nil {
		reply("O gravador de clipes ainda não está ligado.")
		return
	}
	if m.From == nil || m.From.IsBot {
		return
	}
	if m.Chat.Type != "private" {
		if strings.TrimSpace(arg) != "" {
			// Código colado no grupo: apaga na hora, antes que alguém veja.
			if err := b.TG.Delete(ctx, m.Chat.ID, m.MessageID); err != nil {
				b.Log.Info("não deu para apagar o código do grupo", "err", err)
			}
			reply("Isso é só no meu privado. Apaguei sua mensagem; se não sumiu, apaga e gera um código novo na Steam.")
			return
		}
		reply("Manda /demos no meu privado.")
		return
	}
	steam := b.linkedSteam(m.From, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		reply("Primeiro preciso saber quem você é na matilha: manda /eusou com seu nick (ou /matilha com o link da Steam).")
		return
	}
	fields := strings.Fields(arg)
	if len(fields) == 0 {
		status := "\n\nAgora: você ainda não mandou os códigos."
		if c, ok := b.Codes.Get(steam); ok {
			status = "\n\nAgora: ligado desde " + c.At.In(brt).Format("02/01 15:04") + "."
			if c.Broken != "" {
				status = "\n\nAgora: <b>parado</b>, a Steam recusou o código (" + esc(c.Broken) + "). Manda os códigos de novo."
			}
		}
		reply(demosHelp(status))
		return
	}
	if strings.EqualFold(fields[0], "parar") {
		had, err := b.Codes.Delete(steam)
		switch {
		case err != nil:
			reply("Não consegui salvar agora. Tenta de novo daqui a pouco.")
		case had:
			reply("Pronto, apaguei seus códigos. Se quiser, apaga o código de autenticação na página da Steam também.")
		default:
			reply("Você não tinha códigos guardados.")
		}
		return
	}
	// A partir daqui a mensagem tem o código: apaga do chat, deu certo ou não.
	defer func() {
		if err := b.TG.Delete(ctx, m.Chat.ID, m.MessageID); err != nil {
			b.Log.Info("não deu para apagar a mensagem com o código", "err", err)
		}
	}()
	if len(fields) != 2 {
		reply("Manda os dois códigos juntos: <code>/demos AAAA-AAAAA-AAAA CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>")
		return
	}
	auth, known := fields[0], fields[1]
	if clipper.SharePattern.MatchString(auth) && clipper.AuthPattern.MatchString(known) {
		auth, known = known, auth
	}
	err := b.Codes.Set(steam, auth, known, m.From.ID, time.Now())
	switch {
	case errors.Is(err, clipper.ErrBadAuth):
		reply("O código de autenticação tem o formato AAAA-AAAAA-AAAA. Confere na página da Steam.")
	case errors.Is(err, clipper.ErrBadShare):
		reply("O código da partida tem o formato CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx. Confere na página da Steam.")
	case err != nil:
		reply("Não consegui salvar agora. Tenta de novo daqui a pouco.")
	default:
		b.Log.Info("códigos de partida guardados", "steam64", steam)
		reply("Fechado, <b>" + esc(v.ByID[steam].Name) + "</b>. A partir da próxima partida o gravador pega a demo sozinho e o clipe aparece no site. Apaguei sua mensagem com o código.")
	}
}
