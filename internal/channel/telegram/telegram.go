// Package telegram adapts private text messages to a channel handler.
package telegram

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/lakkiy/oi/internal/channel"
)

func receive(allowed map[int64]bool, source string, upd *models.Update) (channel.Incoming, bool) {
	m := upd.Message
	if m == nil || m.From == nil || m.From.IsBot || m.Chat.Type != "private" || !allowed[m.From.ID] ||
		m.Chat.ID != m.From.ID || m.Text == "" {
		return channel.Incoming{}, false
	}
	return channel.Incoming{Source: source, ID: upd.ID, Chat: strconv.FormatInt(m.Chat.ID, 10), Text: m.Text}, true
}

func Run(ctx context.Context, token string, users []int64, handle channel.Handler, warn func()) error {
	if len(users) == 0 || token == "" {
		return errors.New("telegram requires a token and allowed_users")
	}
	allowed := make(map[int64]bool)
	for _, id := range users {
		if id > 0 {
			allowed[id] = true
		}
	}
	if len(allowed) == 0 {
		return errors.New("telegram requires positive user IDs")
	}
	handler := func(ctx context.Context, b *bot.Bot, u *models.Update) {
		msg, ok := receive(allowed, "telegram:"+strconv.FormatInt(b.ID(), 10), u)
		if !ok {
			return
		}
		handle(ctx, msg, func(ctx context.Context, text string) error {
			runes := []rune(text)
			for len(runes) > 0 {
				// Stay below Telegram's 4096 UTF-16 units even for non-BMP text.
				n := min(len(runes), 2000)
				_, err := b.SendMessage(ctx, &bot.SendMessageParams{ChatID: u.Message.Chat.ID, Text: string(runes[:n])})
				if err != nil {
					return errors.New("telegram delivery failed")
				}
				runes = runes[n:]
			}
			return nil
		})
	}
	// Bot API URLs contain the token. Never include SDK errors in logs.
	client := &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	b, err := bot.New(token, bot.WithHTTPClient(30*time.Second, client), bot.WithAllowedUpdates(bot.AllowedUpdates{"message"}),
		bot.WithDefaultHandler(handler), bot.WithErrorsHandler(func(error) { warn() }), bot.WithNotAsyncHandlers())
	if err != nil {
		return errors.New("telegram initialization failed, check token and connectivity")
	}
	b.Start(ctx)
	return ctx.Err()
}
