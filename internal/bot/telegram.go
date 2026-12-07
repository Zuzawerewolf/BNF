package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Telegram struct {
	Token   string
	BaseURL string
	HTTP    *http.Client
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
	KB    Keyboard
}

// O Telegram corta legenda de foto em 1024 caracteres.
const captionMax = 1024

type Message struct {
	MessageID int64  `json:"message_id"`
	Chat      Chat   `json:"chat"`
	From      *User  `json:"from"`
	Text      string `json:"text"`
}

type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

func (t *Telegram) call(ctx context.Context, method string, payload any, out any) error {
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
		"offset": offset, "timeout": timeout, "allowed_updates": []string{"message", "callback_query"},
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

// SendOut manda foto com legenda quando dá; se a foto falhar ou o texto passar do limite, vai como texto.
func (t *Telegram) SendOut(ctx context.Context, chatID int64, o Out, replyTo int64) error {
	base := map[string]any{"chat_id": chatID, "parse_mode": "HTML"}
	if len(o.KB) > 0 {
		base["reply_markup"] = map[string]any{"inline_keyboard": o.KB}
	}
	if replyTo != 0 {
		base["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	if o.Video != "" && len([]rune(o.Text)) <= captionMax {
		p := clone(base)
		p["video"], p["caption"] = o.Video, o.Text
		p["supports_streaming"] = true
		err := t.call(ctx, "sendVideo", p, nil)
		var ae *APIError
		if err == nil || (errors.As(err, &ae) && ae.Code != 400) {
			return err
		}
	}
	if o.Photo != "" && len([]rune(o.Text)) <= captionMax {
		p := clone(base)
		p["photo"], p["caption"] = o.Photo, o.Text
		err := t.call(ctx, "sendPhoto", p, nil)
		var ae *APIError
		if err == nil || (errors.As(err, &ae) && ae.Code != 400) {
			return err
		}
	}
	p := clone(base)
	p["text"] = o.Text
	p["link_preview_options"] = map[string]any{"is_disabled": true}
	return t.call(ctx, "sendMessage", p, nil)
}

func (t *Telegram) AnswerCallback(ctx context.Context, id, text string) error {
	p := map[string]any{"callback_query_id": id}
	if text != "" {
		p["text"] = text
	}
	return t.call(ctx, "answerCallbackQuery", p, nil)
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

func (t *Telegram) SetCommands(ctx context.Context, cmds []Command) error {
	return t.call(ctx, "setMyCommands", map[string]any{"commands": cmds}, nil)
}
