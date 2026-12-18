package bot

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/clipper"
	"github.com/Zuzawerewolf/BNF/internal/stats"
	steamapi "github.com/Zuzawerewolf/BNF/internal/steam"
)

// /demos guarda os códigos que o gravador de clipes precisa para achar as partidas de alguém:
// o código de autenticação do histórico de partidas e o código da última partida. Só no
// privado e só de quem é da matilha. A mensagem com o código é apagada depois de lida.

const steamCodesURL = "https://help.steampowered.com/pt-br/wizard/HelpWithGameIssue/?appid=730&issueid=128"

func demosHelp(status string) string {
	return "<b>Clipes automáticos das suas partidas</b>\n" +
		"Quando uma partida sua (Premier, Competitivo ou Braço Direito) acaba, o gravador da BNF baixa a demo, acha o seu melhor lance e grava no CS2, em 1080p e 120 fps, com HUD de campeonato e câmera lenta. Uns 10 minutos depois o clipe chega aqui no privado e aparece no site, sem Allstar.\n\n" +
		"<b>Passo a passo</b> (uns 2 minutos, uma vez só):\n" +
		"0. Se ainda não fez, diz quem você é na matilha: <code>/eusou seu nick</code>.\n" +
		"1. Abre <a href=\"" + steamCodesURL + "\">essa página da Steam</a>, logado na sua conta. No celular, abre no navegador (não no app da Steam).\n" +
		"2. Em <b>Acessar o histórico de partidas</b>, toca em <b>Criar código de autenticação</b>. Se já tiver criado, ele já aparece ali.\n" +
		"3. Copia o <b>código de autenticação</b>. Ele tem esse formato: <code>AAAA-AAAAA-AAAA</code>.\n" +
		"4. Logo abaixo, copia o <b>código da sua partida mais recente</b>: <code>CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>. Se não aparecer nenhum, joga uma partida de Premier ou Competitivo e volta.\n" +
		"5. Manda os dois aqui, juntos, numa mensagem só:\n<code>/demos AAAA-AAAAA-AAAA CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>\n\n" +
		"Eu confiro na Steam na hora e te digo se deu certo.\n\n" +
		"O código só deixa ver o seu histórico de partidas. Não dá acesso à conta. Fica guardado fora do site, e eu apago a sua mensagem. Pra parar: <code>/demos parar</code>" +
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
		reply(demosHelp("\n\nAgora: primeiro faz o passo 0, o <code>/eusou</code> com seu nick (ou /matilha com o link da Steam), e depois manda os códigos."))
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
		b.startSetup(m.From.ID)
		reply(demosHelp(status) + "\n\nPode também colar um código de cada vez aqui, que eu vou pedindo o próximo.")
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
	b.saveCodes(ctx, m, steam, auth, known, v)
}

// saveCodes confere os códigos na Steam e guarda no perfil da pessoa. Quem chama apaga a
// mensagem com o código.
func (b *Bot) saveCodes(ctx context.Context, m *Message, steam, auth, known string, v *stats.View) {
	reply := func(text string) { b.send(ctx, m.Chat.ID, text, 0) }
	b.mu.Lock()
	delete(b.setups, m.From.ID)
	b.mu.Unlock()
	fail, checked := b.storeCodes(ctx, steam, auth, known, m.From.ID)
	if fail != "" {
		reply(fail + " Apaguei sua mensagem.")
		return
	}
	reply("✅ Fechado, <b>" + esc(v.ByID[steam].Name) + "</b>. " + codesOK(checked) + "\n\nA partir da próxima partida, o gravador pega a demo sozinho. Uns 10 minutos depois que ela acaba, o seu melhor lance chega aqui no privado e aparece no site. Apaguei suas mensagens com os códigos.")
}

func codesOK(checked bool) string {
	if checked {
		return "Conferi na Steam e os códigos valem."
	}
	return "A Steam ainda não respondeu, então confiro mais tarde. Se tiver algo errado, eu te aviso."
}

// storeCodes confere os códigos na Steam e guarda. Devolve o recado do erro (vazio se guardou)
// e se a Steam confirmou. user é quem recebe o clipe no privado do Telegram (0 no Discord).
func (b *Bot) storeCodes(ctx context.Context, steam, auth, known string, user int64) (string, bool) {
	// Confere na Steam antes de guardar: código errado volta na hora, não dias depois.
	checked := false
	if clipper.AuthPattern.MatchString(auth) && clipper.SharePattern.MatchString(known) && b.Steam != nil && b.Steam.Key != "" {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := b.Steam.CheckMatchCodes(cctx, steam, auth, known)
		cancel()
		switch {
		case errors.Is(err, steamapi.ErrMatchAuth):
			return "A Steam recusou o <b>código de autenticação</b>. Confere se copiou certinho, ou cria um novo na <a href=\"" + steamCodesURL + "\">página da Steam</a>, e manda de novo.", false
		case errors.Is(err, steamapi.ErrMatchKnown):
			return "A Steam recusou o <b>código da partida</b>: ele precisa ser de uma partida <b>sua</b> e recente. Copia o \"código da partida mais recente\" da <a href=\"" + steamCodesURL + "\">página da Steam</a> e manda de novo.", false
		case err != nil:
			b.Log.Info("não deu para conferir os códigos na Steam", "err", err)
		default:
			checked = true
		}
	}
	err := b.Codes.Set(steam, auth, known, user, time.Now())
	switch {
	case errors.Is(err, clipper.ErrBadAuth):
		return "O código de autenticação tem o formato AAAA-AAAAA-AAAA. Confere na página da Steam.", false
	case errors.Is(err, clipper.ErrBadShare):
		return "O código da partida tem o formato CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx. Confere na página da Steam.", false
	case err != nil:
		return "Não consegui salvar agora. Tenta de novo daqui a pouco.", false
	}
	b.Log.Info("códigos de partida guardados", "steam64", steam)
	return "", checked
}
