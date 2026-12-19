package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// SendVideoFile sobe um vídeo do disco (até 50 MB, o limite do Telegram para bot) com legenda
// em HTML e devolve o file_id, para reenviar depois sem subir de novo. thumb, se vier, é a
// miniatura (JPEG de até 320 px); sem ela o Telegram usa o primeiro quadro.
func (t *Telegram) SendVideoFile(ctx context.Context, chatID int64, name string, video io.Reader, caption string, dims vidInfo, thumb io.Reader, kb Keyboard) (string, error) {
	if isDCUser(chatID) {
		return "", errDiscordUser
	}
	pr, pw := io.Pipe()
	w := multipart.NewWriter(pw)
	go func() {
		w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
		if th := threadOf(ctx); th != 0 && chatID < 0 {
			w.WriteField("message_thread_id", strconv.FormatInt(th, 10))
		}
		w.WriteField("caption", caption)
		w.WriteField("parse_mode", "HTML")
		w.WriteField("supports_streaming", "true")
		if len(kb) > 0 {
			if raw, err := json.Marshal(map[string]any{"inline_keyboard": kb}); err == nil {
				w.WriteField("reply_markup", string(raw))
			}
		}
		dims.put(func(k, v string) { w.WriteField(k, v) })
		if thumb != nil {
			if part, err := w.CreateFormFile("thumbnail", "capa.jpg"); err == nil {
				io.Copy(part, thumb)
			}
		}
		part, err := w.CreateFormFile("video", name)
		if err == nil {
			_, err = io.Copy(part, video)
		}
		if err == nil {
			err = w.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/bot"+t.Token+"/sendVideo", pr)
	if err != nil {
		pr.Close()
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	// O cliente normal corta em 70 s; um vídeo grande demora mais para subir. Quem manda o
	// limite aqui é o ctx.
	hc := *t.HTTP
	hc.Timeout = 0
	res, err := hc.Do(req)
	if err != nil {
		pr.Close()
		return "", fmt.Errorf("telegram sendVideo: %s", strings.ReplaceAll(err.Error(), t.Token, "***"))
	}
	defer res.Body.Close()
	var env struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
		Result      struct {
			Video struct {
				FileID string `json:"file_id"`
			} `json:"video"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&env); err != nil {
		return "", fmt.Errorf("telegram sendVideo: resposta inválida (HTTP %d)", res.StatusCode)
	}
	if !env.OK {
		return "", &APIError{Method: "sendVideo", Code: env.ErrorCode, Description: env.Description}
	}
	return env.Result.Video.FileID, nil
}

// clipDMMax é o maior vídeo que a bot consegue mandar (o Telegram recusa acima de 50 MB).
const clipDMMax = 50 << 20

// SendClip manda o clipe do gravador da BNF no privado de quem fez o lance, se a pessoa se
// ligou à bot pelo /eusou. Vídeo grande demais vai só com o link do site. Guarda o file_id no
// clipe, para os outros envios (revisão, Central) e o /clips não subirem de novo.
func (b *Bot) SendClip(ctx context.Context, c subs.Clip) error {
	if b.TG == nil || b.Subs == nil || !c.Video() {
		return nil
	}
	chat, ok := b.PrivateChat(c.SteamID)
	if !ok {
		return nil
	}
	caption := "🎬 <b>Clipe novo da sua partida</b>\n" + html.EscapeString(c.Title) +
		"\n\nFeito pelo gravador da BNF, direto da demo. Também está no <a href=\"" + b.clipLink(c) + "\">site</a>."
	return b.sendClipVideo(ctx, chat, c, caption)
}

func (b *Bot) clipLink(c subs.Clip) string {
	return strings.TrimRight(b.Site, "/") + "/clips#m-" + c.ID
}

// sendClipVideo manda o vídeo do clipe com a legenda no chat (no tópico do contexto, se for
// grupo). Reusa o file_id guardado; sem ele, sobe o arquivo com largura e altura e guarda o
// file_id. Vídeo acima do limite do Telegram vai só com a legenda (que tem o link).
func (b *Bot) sendClipVideo(ctx context.Context, chat int64, c subs.Clip, caption string) error {
	if cur, ok := b.Subs.Get(c.ID); ok {
		c = cur
	}
	if c.TGFile != "" && (c.TGThumb || c.Source != subs.SourceBNF || !subs.Posters()) {
		if _, err := b.TG.SendOut(ctx, chat, Out{Text: caption, VideoFile: c.TGFile, KB: b.clipKB(c)}, 0); err == nil {
			return nil
		}
	}
	f, _, err := b.Subs.OpenVideo(c.File)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err == nil && st.Size() > clipDMMax {
		return b.TG.Send(ctx, chat, caption, 0)
	}
	var dims vidInfo
	if err == nil {
		dims, _ = mp4Info(f, st.Size())
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	// A capa (com o logo) vira a miniatura: o clipe do gravador abre do preto.
	var thumb io.Reader
	if p, err := b.Subs.Thumb(ctx, c.ID); err == nil {
		if tf, err := os.Open(p); err == nil {
			defer tf.Close()
			thumb = tf
		}
	}
	id, err := b.TG.SendVideoFile(ctx, chat, filepath.Base(c.File), f, caption, dims, thumb, b.clipKB(c))
	if err != nil {
		return err
	}
	if id != "" {
		b.Subs.Update(c.ID, func(x *subs.Clip) { x.TGFile, x.TGThumb = id, true }) // com a capa, ou sem capa possível: não sobe de novo
	}
	return nil
}

// clipWho é o nome de quem fez o lance, pelo que o site sabe da matilha.
func (b *Bot) clipWho(c subs.Clip) string {
	b.mu.Lock()
	v := b.view
	b.mu.Unlock()
	if v != nil && v.ByID[c.SteamID] != nil && v.ByID[c.SteamID].Name != "" {
		return v.ByID[c.SteamID].Name
	}
	return "alguém da matilha"
}

// featureLines são as linhas de jogada da partida e de MVP da matilha do clipe, no estilo
// das transmissões de campeonato: o selo, quem, e os números.
func (b *Bot) featureLines(c subs.Clip) []string {
	who := b.clipWho(c)
	var out []string
	for _, f := range c.Feature {
		switch f {
		case "jogada":
			out = append(out, "🏆 <b>JOGADA DA PARTIDA</b>\n<b>"+html.EscapeString(who)+"</b> · "+html.EscapeString(c.Title))
		case "mvp":
			line := "⭐ <b>MVP DA MATILHA</b>\n<b>" + html.EscapeString(who) + "</b>"
			if c.Stats != "" {
				line += " · " + html.EscapeString(c.Stats)
			}
			if !slices.Contains(c.Feature, "jogada") {
				line += "\nMelhor lance: " + html.EscapeString(c.Title)
			}
			out = append(out, line)
		}
	}
	return out
}

// PostFeature posta na Central do Abalo o clipe que é a jogada da partida ou o melhor lance
// do MVP da matilha, marcado como beta. Sem tópico da Central escolhido, não posta.
func (b *Bot) PostFeature(ctx context.Context, c subs.Clip) {
	if len(c.Feature) == 0 {
		return
	}
	b.postCentral(ctx, c, b.featureLines(c))
}

// PostClip posta na Central do Abalo um clipe que alguém escolheu (gravador com -postar),
// com os destaques dele se tiver.
func (b *Bot) PostClip(ctx context.Context, c subs.Clip) {
	lines := b.featureLines(c)
	if len(lines) == 0 {
		lines = []string{"🎬 <b>" + html.EscapeString(b.clipWho(c)) + "</b> · " + html.EscapeString(c.Title)}
	}
	b.postCentral(ctx, c, lines)
}

func (b *Bot) postCentral(ctx context.Context, c subs.Clip, lines []string) {
	if b.TG == nil || b.Subs == nil || !c.Video() || len(lines) == 0 {
		return
	}
	b.mu.Lock()
	a := b.state.Abalo
	b.mu.Unlock()
	if a == nil {
		return
	}
	when := ""
	if !c.PlayedAt.IsZero() {
		when = " · " + c.PlayedAt.In(brt).Format("02/01 15:04")
	}
	caption := "🧪 <b>BETA</b> · gravador automático da BNF\n\n" + strings.Join(lines, "\n\n") +
		"\n\n🗺️ " + html.EscapeString(c.Map) + when +
		"\n\nDireto da demo, sem ninguém editar, e ainda em teste: fala aqui o que achou. <a href=\"" + b.clipLink(c) + "\">No site</a>."
	if err := b.sendClipVideo(WithThread(ctx, a.Thread), a.Chat, c, caption); err != nil {
		b.Log.Warn("clipe não foi para a Central", "id", c.ID, "err", err)
	}
}

// ReviewClip manda todo clipe do gravador também no privado dos admins, para conferir
// enquanto o gravador está em teste. Quem fez o lance já recebe pelo SendClip.
func (b *Bot) ReviewClip(ctx context.Context, c subs.Clip) {
	if b.TG == nil || b.Subs == nil || !c.Video() {
		return
	}
	owner, _ := b.PrivateChat(c.SteamID)
	caption := "🔎 <b>Revisão do gravador</b>\n" + html.EscapeString(c.Title)
	if lines := b.featureLines(c); len(lines) > 0 {
		caption += "\n\n" + strings.Join(lines, "\n\n") + "\n(vai para a Central do Abalo)"
	}
	caption += "\n\n<a href=\"" + b.clipLink(c) + "\">No site</a>"
	ids := make([]int64, 0, len(b.Admins))
	for id, ok := range b.Admins {
		if ok && id > 0 && id != owner {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := b.sendClipVideo(ctx, id, c, caption); err != nil {
			b.Log.Warn("clipe não foi para a revisão", "id", c.ID, "admin", id, "err", err)
		}
	}
}
