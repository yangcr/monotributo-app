package telegram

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

// client is a minimal Telegram Bot API client (only the methods the bot uses).
type client struct {
	base  string // e.g. https://api.telegram.org
	token string
	http  *http.Client
}

func newClient(base, token string) *client {
	// Long polling waits up to pollTimeout on the server side.
	return &client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: pollTimeout + 20*time.Second}}
}

// apiError is an error answered by the Bot API.
type apiError struct {
	Method     string
	Code       int
	Desc       string
	RetryAfter int
}

func (e *apiError) Error() string {
	return fmt.Sprintf("telegram %s: %d %s", e.Method, e.Code, e.Desc)
}

// unauthorized reports whether err means the token is wrong or revoked.
func unauthorized(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Code == http.StatusUnauthorized
}

func (c *client) call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/bot"+c.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return c.scrub(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return c.scrub(err)
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		ErrorCode   int             `json:"error_code"`
		Description string          `json:"description"`
		Parameters  *struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&r); err != nil {
		return fmt.Errorf("telegram %s: respuesta inválida (HTTP %d)", method, resp.StatusCode)
	}
	if !r.OK {
		e := &apiError{Method: method, Code: r.ErrorCode, Desc: r.Description}
		if e.Code == 0 {
			e.Code = resp.StatusCode
		}
		if r.Parameters != nil {
			e.RetryAfter = r.Parameters.RetryAfter
		}
		return e
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// scrub removes the token from transport errors: *url.Error includes the
// request URL, and the token is part of it.
func (c *client) scrub(err error) error {
	if c.token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), c.token, "<token>"))
}

type user struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	FirstName string `json:"first_name"`
}

type chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type message struct {
	MessageID int64  `json:"message_id"`
	From      *user  `json:"from"`
	Chat      chat   `json:"chat"`
	Text      string `json:"text"`
}

type callbackQuery struct {
	ID      string   `json:"id"`
	From    user     `json:"from"`
	Message *message `json:"message"`
	Data    string   `json:"data"`
}

type update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *message       `json:"message"`
	CallbackQuery *callbackQuery `json:"callback_query"`
}

type button struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data"`
}

type keyboard struct {
	InlineKeyboard [][]button `json:"inline_keyboard"`
}

func (c *client) getMe(ctx context.Context) (*user, error) {
	var u user
	return &u, c.call(ctx, "getMe", struct{}{}, &u)
}

func (c *client) getUpdates(ctx context.Context, offset int64) ([]update, error) {
	var ups []update
	err := c.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": int(pollTimeout / time.Second),
		"allowed_updates": []string{"message", "callback_query"},
	}, &ups)
	return ups, err
}

func (c *client) send(ctx context.Context, chatID int64, text string, kb *keyboard) error {
	p := map[string]any{
		"chat_id": chatID, "text": text, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if kb != nil {
		p["reply_markup"] = kb
	}
	return c.call(ctx, "sendMessage", p, nil)
}

func (c *client) edit(ctx context.Context, chatID, messageID int64, text string) error {
	return c.call(ctx, "editMessageText", map[string]any{
		"chat_id": chatID, "message_id": messageID, "text": text, "parse_mode": "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}, nil)
}

func (c *client) answerCallback(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}

func (c *client) setCommands(ctx context.Context) error {
	type cmd struct {
		Command     string `json:"command"`
		Description string `json:"description"`
	}
	cmds := make([]cmd, len(commands))
	for i, c := range commands {
		cmds[i] = cmd{c.name, c.desc}
	}
	return c.call(ctx, "setMyCommands", map[string]any{"commands": cmds}, nil)
}
