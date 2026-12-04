package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"tg-bot-delivery/internal/bot"
	"tg-bot-delivery/internal/storage"
)

func TestLoadEnvMissingFileIsOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.env")
	if err := loadEnv(path); err != nil {
		t.Errorf("loadEnv(missing file) = %v, want nil", err)
	}
}

func TestLoadEnvReadsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("BOT_TEST_TOKEN=from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOT_TEST_TOKEN", "")
	_ = os.Unsetenv("BOT_TEST_TOKEN")

	if err := loadEnv(path); err != nil {
		t.Fatalf("loadEnv: %v", err)
	}
	if got := os.Getenv("BOT_TEST_TOKEN"); got != "from-file" {
		t.Errorf("BOT_TEST_TOKEN = %q", got)
	}
}

func TestKeyboardMarkup(t *testing.T) {
	kb := bot.Keyboard{
		{{Text: "Ozon"}, {Text: "Wildberries"}},
		{{Text: "Отправить контакт", Contact: true}},
	}
	markup := keyboardMarkup(kb)

	if len(markup.Keyboard) != 2 || len(markup.Keyboard[0]) != 2 {
		t.Fatalf("markup = %+v", markup)
	}
	if markup.Keyboard[0][0].Text != "Ozon" {
		t.Errorf("first button = %q", markup.Keyboard[0][0].Text)
	}
	if !markup.Keyboard[1][0].RequestContact {
		t.Error("contact button must request contact")
	}
	if !markup.ResizeKeyboard {
		t.Error("ResizeKeyboard must be true")
	}
}

func TestEnsureKeyFingerprint(t *testing.T) {
	repo, err := storage.Open(filepath.Join(t.TempDir(), "bot.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer func() { _ = repo.Close() }()

	ctx := context.Background()
	key := bytes.Repeat([]byte{1}, 32)

	if err := ensureKeyFingerprint(ctx, repo, key); err != nil {
		t.Fatalf("first ensureKeyFingerprint: %v", err)
	}
	if err := ensureKeyFingerprint(ctx, repo, key); err != nil {
		t.Fatalf("second ensureKeyFingerprint: %v", err)
	}

	other := bytes.Repeat([]byte{2}, 32)
	if err := ensureKeyFingerprint(ctx, repo, other); err == nil {
		t.Fatal("different key: expected error")
	}
}

func TestFromTelegram(t *testing.T) {
	m := &tgbotapi.Message{
		Chat: &tgbotapi.Chat{ID: 10},
		From: &tgbotapi.User{ID: 20, FirstName: "Иван", LastName: "Петров"},
		Text: "привет",
		Contact: &tgbotapi.Contact{
			PhoneNumber: "+79990000000",
		},
	}
	in := fromTelegram(m)
	if in.ChatID != 10 || in.UserID != 20 || in.UserName != "Иван Петров" || in.Phone != "+79990000000" {
		t.Errorf("update = %+v", in)
	}
}
