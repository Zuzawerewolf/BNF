package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zuzawerewolf/BNF/internal/subs"
)

// SendVideoFile sobe um vídeo do disco (até 50 MB, o limite do Telegram para bot) com legenda
// em HTML e devolve o file_id, para reenviar depois sem subir de novo.
func (t *Telegram) SendVideoFile(ctx context.Context, chatID int64, name string, video io.Reader, caption string, dims vidInfo) (string, error) {
	pr, pw := io.Pipe()
	w := multipart.NewWriter(pw)
	go func() {
		w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
		w.WriteField("caption", caption)
		w.WriteField("parse_mode", "HTML")
		w.WriteField("supports_streaming", "true")
		dims.put(func(k, v string) { w.WriteField(k, v) })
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
// clipe, para o /clips da bot reenviar sem subir de novo.
func (b *Bot) SendClip(ctx context.Context, c subs.Clip) error {
	if b.TG == nil || b.Subs == nil || !c.Video() {
		return nil
	}
	chat, ok := b.PrivateChat(c.SteamID)
	if !ok {
		return nil
	}
	link := strings.TrimRight(b.Site, "/") + "/clips#m-" + c.ID
	caption := "🎬 <b>Clipe novo da sua partida</b>\n" + html.EscapeString(c.Title) +
		"\n\nFeito pelo gravador da BNF, direto da demo. Também está no <a href=\"" + link + "\">site</a>."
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
	id, err := b.TG.SendVideoFile(ctx, chat, filepath.Base(c.File), f, caption, dims)
	if err != nil {
		return err
	}
	if id != "" {
		b.Subs.Update(c.ID, func(x *subs.Clip) { x.TGFile = id })
	}
	return nil
}
