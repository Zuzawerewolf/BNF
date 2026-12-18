package bot

import (
	"context"
	"regexp"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/stats"
)

// O /configurar pede os dois códigos do gravador um de cada vez, no privado. A pessoa só cola
// o código; a bot apaga a mensagem, guarda o primeiro e pede o segundo. Também vale colar os
// dois juntos, ou colar um código sem ter mandado /configurar antes.

// setupTTL é quanto a bot espera o próximo código depois do /configurar.
const setupTTL = 30 * time.Minute

type setup struct {
	auth  string
	until time.Time
}

var (
	authIn  = regexp.MustCompile(`\b[A-Za-z0-9]{4}-[A-Za-z0-9]{5}-[A-Za-z0-9]{4}\b`)
	shareIn = regexp.MustCompile(`\bCSGO(-[ABCDEFGHJKLMNOPQRSTUVWXYZabcdefhijkmnopqrstuvwxyz23456789]{5}){5}\b`)
)

func setupAskAuth(name string) string {
	return "🎬 <b>Clipes automáticos, " + esc(name) + "</b>\n" +
		"Depois disso, toda partida sua de Premier, Competitivo ou Braço Direito vira clipe sozinha: o gravador da BNF baixa a demo, acha o seu melhor lance e grava em 1080p e 120 fps, com HUD e câmera lenta. Uns 10 minutos depois, o clipe chega aqui.\n\n" +
		"<b>1.</b> Abre <a href=\"" + steamCodesURL + "\">essa página da Steam</a>, logado na sua conta. No celular, abre no navegador (não no app da Steam).\n" +
		"<b>2.</b> Em <b>Acessar o histórico de partidas</b>, toca em <b>Criar código de autenticação</b>. Se já tiver criado, ele já aparece ali.\n" +
		"<b>3.</b> Copia o <b>código de autenticação</b> (<code>AAAA-AAAAA-AAAA</code>) e cola aqui.\n\n" +
		"Eu apago a mensagem com o código assim que leio. Ele só deixa ver o seu histórico de partidas, não dá acesso à conta."
}

const setupAskShare = "👍 Guardei o código de autenticação e apaguei sua mensagem.\n\n" +
	"<b>4.</b> Agora, na mesma página da Steam, logo abaixo, copia o <b>código da sua partida mais recente</b> (<code>CSGO-xxxxx-xxxxx-xxxxx-xxxxx-xxxxx</code>) e cola aqui.\n" +
	"Se não aparecer nenhum, joga uma partida de Premier ou Competitivo e volta."

// cmdConfigurar começa o cadastro guiado.
func (b *Bot) cmdConfigurar(ctx context.Context, m *Message, v *stats.View) {
	reply := func(text string) { b.send(ctx, m.Chat.ID, text, 0) }
	if b.Codes == nil {
		reply("O gravador de clipes ainda não está ligado.")
		return
	}
	if m.From == nil || m.From.IsBot {
		return
	}
	if m.Chat.Type != "private" {
		if link := b.deepLink("configurar"); link != "" {
			reply("Isso é no meu privado: <a href=\"" + link + "\">toca aqui</a> para começar.")
		} else {
			reply("Manda /configurar no meu privado.")
		}
		return
	}
	steam := b.linkedSteam(m.From, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		reply("Primeiro preciso saber quem você é na matilha: manda <code>/eusou seu nick</code> (ou /matilha com o link da Steam) e depois /configurar de novo.")
		return
	}
	b.startSetup(m.From.ID)
	text := setupAskAuth(v.ByID[steam].Name)
	if c, ok := b.Codes.Get(steam); ok && c.Broken == "" {
		text = "Você já está ligado desde " + c.At.In(brt).Format("02/01 15:04") + ". Se quiser trocar os códigos, segue abaixo; pra parar, <code>/demos parar</code>.\n\n" + text
	}
	reply(text)
}

func (b *Bot) startSetup(user int64) {
	b.mu.Lock()
	if b.setups == nil {
		b.setups = map[int64]setup{}
	}
	b.setups[user] = setup{until: time.Now().Add(setupTTL)}
	b.mu.Unlock()
}

// setupText trata o código colado no privado. Devolve false se a mensagem não tem código e
// não tem /configurar em andamento, para o resto do privado cuidar dela.
func (b *Bot) setupText(ctx context.Context, m *Message, v *stats.View) bool {
	if b.Codes == nil || m.From == nil || m.Text == "" {
		return false
	}
	auth, share := authIn.FindString(m.Text), shareIn.FindString(m.Text)
	b.mu.Lock()
	st, pending := b.setups[m.From.ID]
	if pending && time.Now().After(st.until) {
		delete(b.setups, m.From.ID)
		pending = false
	}
	b.mu.Unlock()
	if auth == "" && share == "" {
		if pending {
			b.send(ctx, m.Chat.ID, "Não achei o código nessa mensagem. Cola só o código, do jeito que a Steam mostra. Pra começar de novo: /configurar", 0)
			return true
		}
		return false
	}
	// Tem código: apaga do chat, dê certo ou não.
	defer func() {
		if err := b.TG.Delete(ctx, m.Chat.ID, m.MessageID); err != nil {
			b.Log.Info("não deu para apagar a mensagem com o código", "err", err)
		}
	}()
	steam := b.linkedSteam(m.From, v)
	if steam == "" || v == nil || v.ByID[steam] == nil || v.ByID[steam].Guest {
		b.send(ctx, m.Chat.ID, "Apaguei sua mensagem com o código. Antes, preciso saber quem você é: manda <code>/eusou seu nick</code> e depois /configurar.", 0)
		return true
	}
	if auth == "" {
		auth = st.auth
	}
	switch {
	case auth != "" && share != "":
		b.saveCodes(ctx, m, steam, auth, share, v)
	case auth != "":
		b.mu.Lock()
		if b.setups == nil {
			b.setups = map[int64]setup{}
		}
		b.setups[m.From.ID] = setup{auth: auth, until: time.Now().Add(setupTTL)}
		b.mu.Unlock()
		b.send(ctx, m.Chat.ID, setupAskShare, 0)
	case !pending && b.Board != nil && b.hasCodes(steam):
		// Já está ligado e colou um código de partida: é pedido de partida.
		b.requestMatch(ctx, m, steam, share)
	default:
		b.startSetup(m.From.ID)
		b.send(ctx, m.Chat.ID, "Apaguei sua mensagem. Esse é o código da partida; antes dele preciso do <b>código de autenticação</b> (<code>AAAA-AAAAA-AAAA</code>), da mesma <a href=\""+steamCodesURL+"\">página da Steam</a>. Cola ele aqui e depois o da partida de novo.", 0)
	}
	return true
}

func (b *Bot) hasCodes(steam string) bool {
	c, ok := b.Codes.Get(steam)
	return ok && c.Broken == ""
}
