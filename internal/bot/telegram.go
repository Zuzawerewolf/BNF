package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Telegram struct {
	Token   string
	BaseURL string
	HTTP    *http.Client
	// Probe lê o tamanho dos vídeos mandados por link (mp4info.go). O main liga; nos testes
	// fica desligado, para não ir à rede.
	Probe bool
}

func NewTelegram(token string) *Telegram {
	return &Telegram{Token: token, BaseURL: "https://api.telegram.org", HTTP: &http.Client{Timeout: 70 * time.Second}}
}

type APIError struct {
	Method      string
	Code        int
	Description string
	RetryAfter  int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Description)
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
	InlineQuery   *InlineQuery   `json:"inline_query"`
}

type InlineQuery struct {
	ID    string `json:"id"`
	From  *User  `json:"from"`
	Query string `json:"query"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    *User    `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

// Button é um botão inline: Data volta como callback, URL abre o link.
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data,omitempty"`
	URL  string `json:"url,omitempty"`
}

type Keyboard [][]Button

// Out é uma mensagem pronta para mandar. Photo e Video são URLs que o Telegram busca sozinho.
type Out struct {
	Text  string
	Photo string
	Video string
	// VideoFile é um file_id do Telegram; vem antes de Video quando os dois existem.
	VideoFile string
	KB        Keyboard
}

func (o Out) media() (kind, ref string) {
	switch {
	case o.VideoFile != "":
		return "video", o.VideoFile
	case o.Video != "":
		return "video", o.Video
	case o.Photo != "":
		return "photo", o.Photo
	}
	return "", ""
}

// O Telegram corta legenda de foto em 1024 caracteres.
const captionMax = 1024

type Message struct {
	MessageID int64    `json:"message_id"`
	Chat      Chat     `json:"chat"`
	From      *User    `json:"from"`
	Text      string   `json:"text"`
	Caption   string   `json:"caption"`
	Photo     []File   `json:"photo"`
	Video     *File    `json:"video"`
	Animation *File    `json:"animation"`
	Document  *File    `json:"document"`
	ReplyTo   *Message `json:"reply_to_message"`
	// ThreadID é o tópico do fórum; IsTopic diz que a mensagem é de um tópico que não é o geral.
	ThreadID int64 `json:"message_thread_id"`
	IsTopic  bool  `json:"is_topic_message"`
}

// File é o pedaço comum de vídeo, documento e foto que a bot usa.
type File struct {
	FileID   string `json:"file_id"`
	FileSize int64  `json:"file_size"`
	MimeType string `json:"mime_type"`
	FileName string `json:"file_name"`
	Duration int    `json:"duration"`
}

// HasMedia diz se a mensagem é foto, vídeo ou animação, o que muda como ela é editada.
func (m *Message) HasMedia() bool {
	return m != nil && (len(m.Photo) > 0 || m.Video != nil || m.Animation != nil || m.Document != nil)
}

// VideoFile devolve o vídeo da mensagem: vídeo, GIF do Telegram ou documento de vídeo.
func (m *Message) VideoFile() *File {
	if m == nil {
		return nil
	}
	if m.Video != nil {
		return m.Video
	}
	if m.Animation != nil {
		return m.Animation
	}
	if d := m.Document; d != nil && strings.HasPrefix(d.MimeType, "video/") {
		return d
	}
	return nil
}

type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

func (t *Telegram) call(ctx context.Context, method string, payload any, out any) error {
	if p, ok := payload.(map[string]any); ok {
		for _, k := range []string{"chat_id", "user_id"} {
			if id, ok := p[k].(int64); ok && isDCUser(id) {
				return errDiscordUser
			}
		}
	}
	if th := threadOf(ctx); th != 0 && strings.HasPrefix(method, "send") {
		// Tópico só existe em grupo; chat privado recusaria o campo.
		if p, ok := payload.(map[string]any); ok {
			if id, ok := p["chat_id"].(int64); ok && id < 0 {
				p["message_thread_id"] = th
			}
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/bot"+t.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := t.HTTP.Do(req)
	if err != nil {
		// A URL do erro carrega o token.
		return fmt.Errorf("telegram %s: %s", method, strings.ReplaceAll(err.Error(), t.Token, "***"))
	}
	defer res.Body.Close()
	var env struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&env); err != nil {
		return fmt.Errorf("telegram %s: resposta inválida (HTTP %d)", method, res.StatusCode)
	}
	if !env.OK {
		return &APIError{Method: method, Code: env.ErrorCode, Description: env.Description, RetryAfter: env.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

func (t *Telegram) GetMe(ctx context.Context) (User, error) {
	var u User
	err := t.call(ctx, "getMe", map[string]any{}, &u)
	return u, err
}

func (t *Telegram) GetUpdates(ctx context.Context, offset int64, timeout int) ([]Update, error) {
	var ups []Update
	err := t.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": timeout, "allowed_updates": []string{"message", "callback_query", "inline_query"},
	}, &ups)
	return ups, err
}

func (t *Telegram) Send(ctx context.Context, chatID int64, html string, replyTo int64) error {
	p := map[string]any{
		"chat_id": chatID, "text": html, "parse_mode": "HTML",
		"link_preview_options": map[string]any{"is_disabled": true},
	}
	if replyTo != 0 {
		p["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	return t.call(ctx, "sendMessage", p, nil)
}

// SendOut manda o vídeo pela URL quando cabe na legenda. Se o Telegram recusar a URL
// (400), a mesma mensagem sai como texto: o player não vem, mas o aviso não se perde.
// Foto segue a mesma regra. O caminho feliz do clipe é sendVideo.
func (t *Telegram) SendOut(ctx context.Context, chatID int64, o Out, replyTo int64) (int64, error) {
	base := map[string]any{"chat_id": chatID, "parse_mode": "HTML"}
	if len(o.KB) > 0 {
		base["reply_markup"] = map[string]any{"inline_keyboard": o.KB}
	}
	if replyTo != 0 {
		base["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	send := func(method string, p map[string]any) (int64, error) {
		// Só o id. O resto da mensagem (foto, duração) não pode fazer a resposta perder o número.
		var msg struct {
			MessageID int64 `json:"message_id"`
		}
		err := t.call(ctx, method, p, &msg)
		return msg.MessageID, err
	}
	var dims vidInfo
	if o.Video != "" && t.Probe && len([]rune(o.Text)) <= captionMax {
		dims = t.videoInfo(ctx, o.Video)
	}
	if o.VideoFile != "" && len([]rune(o.Text)) <= captionMax {
		p := clone(base)
		p["video"], p["caption"] = o.VideoFile, o.Text
		dims.put(func(k, v string) { p[k] = v })
		id, err := send("sendVideo", p)
		var ae *APIError
		if err == nil || (errors.As(err, &ae) && ae.Code != 400) {
			return id, err
		}
	}
	if o.Video != "" && len([]rune(o.Text)) <= captionMax {
		p := clone(base)
		p["video"], p["caption"] = o.Video, o.Text
		p["supports_streaming"] = true
		dims.put(func(k, v string) { p[k] = v })
		id, err := send("sendVideo", p)
		var ae *APIError
		if err == nil || (errors.As(err, &ae) && ae.Code != 400) {
			return id, err
		}
	}
	if o.Photo != "" && len([]rune(o.Text)) <= captionMax {
		p := clone(base)
		p["photo"], p["caption"] = o.Photo, o.Text
		id, err := send("sendPhoto", p)
		var ae *APIError
		if err == nil || (errors.As(err, &ae) && ae.Code != 400) {
			return id, err
		}
	}
	p := clone(base)
	p["text"] = o.Text
	p["link_preview_options"] = map[string]any{"is_disabled": true}
	return send("sendMessage", p)
}

func (t *Telegram) AnswerCallback(ctx context.Context, id, text string) error {
	p := map[string]any{"callback_query_id": id}
	if text != "" {
		p["text"] = text
	}
	return t.call(ctx, "answerCallbackQuery", p, nil)
}

// notModified é o erro que o Telegram devolve quando a edição não muda nada.
func notModified(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == 400 && strings.Contains(ae.Description, "not modified")
}

// Edit troca o conteúdo de uma mensagem da bot no lugar, sem mandar outra.
// Texto vira texto e mídia vira mídia; o resto o chamador resolve apagando e mandando de novo.
func (t *Telegram) Edit(ctx context.Context, chatID, msgID int64, o Out) error {
	p := map[string]any{"chat_id": chatID, "message_id": msgID}
	if len(o.KB) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": o.KB}
	}
	kind, ref := o.media()
	var err error
	if kind == "" {
		p["text"], p["parse_mode"] = o.Text, "HTML"
		p["link_preview_options"] = map[string]any{"is_disabled": true}
		err = t.call(ctx, "editMessageText", p, nil)
	} else {
		media := map[string]any{"type": kind, "media": ref, "caption": o.Text, "parse_mode": "HTML"}
		if kind == "video" {
			media["supports_streaming"] = true
		}
		p["media"] = media
		err = t.call(ctx, "editMessageMedia", p, nil)
	}
	if notModified(err) {
		return nil
	}
	return err
}

func (t *Telegram) Delete(ctx context.Context, chatID, msgID int64) error {
	return t.call(ctx, "deleteMessage", map[string]any{"chat_id": chatID, "message_id": msgID}, nil)
}

// FilePath pergunta ao Telegram onde baixar um arquivo. Bots só baixam até 20 MB.
func (t *Telegram) FilePath(ctx context.Context, fileID string) (string, error) {
	var f struct {
		FilePath string `json:"file_path"`
	}
	if err := t.call(ctx, "getFile", map[string]any{"file_id": fileID}, &f); err != nil {
		return "", err
	}
	if f.FilePath == "" {
		return "", fmt.Errorf("telegram getFile: sem caminho")
	}
	return f.FilePath, nil
}

// Download abre o arquivo do Telegram para leitura.
func (t *Telegram) Download(ctx context.Context, filePath string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL+"/file/bot"+t.Token+"/"+filePath, nil)
	if err != nil {
		return nil, err
	}
	res, err := t.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("telegram download: %s", strings.ReplaceAll(err.Error(), t.Token, "***"))
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("telegram download: HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}

// MemberStatus devolve o status de alguém num chat: creator, administrator, member, restricted, left ou kicked.
func (t *Telegram) MemberStatus(ctx context.Context, chatID, userID int64) (string, error) {
	_, status, err := t.Member(ctx, chatID, userID)
	return status, err
}

// Member devolve a pessoa e o status dela no chat.
func (t *Telegram) Member(ctx context.Context, chatID, userID int64) (User, string, error) {
	var m struct {
		Status string `json:"status"`
		User   User   `json:"user"`
	}
	err := t.call(ctx, "getChatMember", map[string]any{"chat_id": chatID, "user_id": userID}, &m)
	if m.User.ID == 0 {
		m.User.ID = userID
	}
	return m.User, m.Status, err
}

// Admins lista quem administra o grupo. A bot não consegue listar o grupo inteiro.
func (t *Telegram) Admins(ctx context.Context, chatID int64) ([]User, error) {
	var ms []struct {
		User User `json:"user"`
	}
	if err := t.call(ctx, "getChatAdministrators", map[string]any{"chat_id": chatID}, &ms); err != nil {
		return nil, err
	}
	out := make([]User, 0, len(ms))
	for _, m := range ms {
		if m.User.ID != 0 && !m.User.IsBot {
			out = append(out, m.User)
		}
	}
	return out, nil
}

// AnswerInline responde uma busca do modo inline.
func (t *Telegram) AnswerInline(ctx context.Context, id string, results []map[string]any, button map[string]any) error {
	if results == nil {
		results = []map[string]any{}
	}
	p := map[string]any{"inline_query_id": id, "results": results, "cache_time": 60}
	if button != nil {
		p["button"] = button
	}
	return t.call(ctx, "answerInlineQuery", p, nil)
}

// SetDescription preenche o "o que essa bot faz" e o texto curto do perfil.
func (t *Telegram) SetDescription(ctx context.Context, long, short string) error {
	if err := t.call(ctx, "setMyDescription", map[string]any{"description": long}, nil); err != nil {
		return err
	}
	return t.call(ctx, "setMyShortDescription", map[string]any{"short_description": short}, nil)
}

func clone(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+3)
	for k, v := range m {
		out[k] = v
	}
	return out
}

type Command struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// SetCommands define a lista de comandos. scope vazio vale para todo lugar;
// "all_private_chats" e "all_group_chats" separam privado e grupo.
func (t *Telegram) SetCommands(ctx context.Context, cmds []Command, scope string) error {
	p := map[string]any{"commands": cmds}
	if scope != "" {
		p["scope"] = map[string]any{"type": scope}
	}
	return t.call(ctx, "setMyCommands", p, nil)
}

// SendMsg manda texto com botões e devolve o id da mensagem, para editar depois.
func (t *Telegram) SendMsg(ctx context.Context, chatID int64, o Out, replyTo int64) (int64, error) {
	p := map[string]any{
		"chat_id": chatID, "text": o.Text, "parse_mode": "HTML",
		"link_preview_options": map[string]any{"is_disabled": true},
	}
	if len(o.KB) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": o.KB}
	}
	if replyTo != 0 {
		p["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	var m Message
	if err := t.call(ctx, "sendMessage", p, &m); err != nil {
		return 0, err
	}
	return m.MessageID, nil
}

// SendPhotoFile sobe uma imagem PNG gerada aqui, com legenda em HTML.
func (t *Telegram) SendPhotoFile(ctx context.Context, chatID int64, png []byte, caption string, kb ...Keyboard) error {
	if isDCUser(chatID) {
		return errDiscordUser
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	w.WriteField("caption", caption)
	w.WriteField("parse_mode", "HTML")
	if th := threadOf(ctx); th != 0 && chatID < 0 {
		w.WriteField("message_thread_id", strconv.FormatInt(th, 10))
	}
	if len(kb) > 0 && len(kb[0]) > 0 {
		if js, err := json.Marshal(map[string]any{"inline_keyboard": kb[0]}); err == nil {
			w.WriteField("reply_markup", string(js))
		}
	}
	part, err := w.CreateFormFile("photo", "card.png")
	if err != nil {
		return err
	}
	part.Write(png)
	w.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.BaseURL+"/bot"+t.Token+"/sendPhoto", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := t.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("telegram sendPhoto: %s", strings.ReplaceAll(err.Error(), t.Token, "***"))
	}
	defer res.Body.Close()
	var env struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&env); err != nil {
		return fmt.Errorf("telegram sendPhoto: resposta inválida (HTTP %d)", res.StatusCode)
	}
	if !env.OK {
		return &APIError{Method: "sendPhoto", Code: env.ErrorCode, Description: env.Description}
	}
	return nil
}
