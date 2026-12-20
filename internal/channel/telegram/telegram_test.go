package telegram

import (
	"testing"

	"github.com/go-telegram/bot/models"
	"github.com/lakkiy/oi/internal/channel"
)

func TestPrivateTextAllowlist(t *testing.T) {
	allowed := map[int64]bool{42: true}
	for _, tc := range []struct {
		name   string
		mutate func(*models.Message)
		accept bool
	}{
		{"private", func(*models.Message) {}, true},
		{"unlisted", func(m *models.Message) { m.From.ID = 99; m.Chat.ID = 99 }, false},
		{"bot", func(m *models.Message) { m.From.IsBot = true }, false},
		{"missing sender", func(m *models.Message) { m.From = nil }, false},
		{"group", func(m *models.Message) { m.Chat.Type = "group" }, false},
		{"other chat", func(m *models.Message) { m.Chat.ID = 7 }, false},
		{"non-text", func(m *models.Message) { m.Text = "" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg := &models.Message{From: &models.User{ID: 42}, Chat: models.Chat{Type: "private", ID: 42}, Text: "hello"}
			tc.mutate(msg)
			got, ok := receive(allowed, "telegram:1", &models.Update{ID: 14, Message: msg})
			want := channel.Incoming{Source: "telegram:1", Chat: "42", ID: 14, Text: "hello"}
			if ok != tc.accept || ok && got != want {
				t.Fatal(got, ok)
			}
		})
	}
	if _, ok := receive(allowed, "telegram:1", &models.Update{}); ok {
		t.Fatal("accepted empty update")
	}
}
