package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"

	"tg-bot-delivery/internal/bot"
	"tg-bot-delivery/internal/config"
	"tg-bot-delivery/internal/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("бот остановлен с ошибкой", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadEnv(".env"); err != nil {
		slog.Warn("не удалось прочитать .env", "error", err)
	}

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	repo, err := storage.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() {
		if err := repo.Close(); err != nil {
			slog.Error("не удалось закрыть базу", "error", err)
		}
	}()

	if cfg.KeySource == "generated" {
		slog.Warn("ключ шифрования создан автоматически — сохраните файл data/secret.key, иначе старые коды выдачи не расшифровать")
	}
	if err := ensureKeyFingerprint(context.Background(), repo, cfg.SecretKey); err != nil {
		return err
	}

	api, err := tgbotapi.NewBotAPI(cfg.BotToken)
	if err != nil {
		return err
	}
	slog.Info("бот запущен", "username", api.Self.UserName)

	b := bot.New(repo, &telegramMessenger{api: api}, bot.Options{
		SecretKey: cfg.SecretKey,
		AdminIDs:  cfg.AdminIDs,
		Location:  cfg.Location,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	updates := tgbotapi.NewUpdate(0)
	updates.Timeout = 30

	ch := api.GetUpdatesChan(updates)
	go func() {
		<-ctx.Done()
		api.StopReceivingUpdates()
	}()

	for update := range ch {
		if update.Message == nil || update.Message.From == nil {
			continue
		}
		in := fromTelegram(update.Message)
		if err := b.Handle(ctx, in); err != nil {
			slog.Error("ошибка обработки сообщения", "chat_id", in.ChatID, "error", err)
		}
	}

	slog.Info("бот остановлен")
	return nil
}

// loadEnv подгружает переменные из файла .env, не перетирая уже заданные.
// Отсутствие файла не считается ошибкой.
func loadEnv(path string) error {
	err := godotenv.Load(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

const keyFingerprintSetting = "encryption_key_fingerprint"

// ensureKeyFingerprint не даёт запуститься с другим ключом шифрования:
// иначе старые коды выдачи станут нечитаемыми.
func ensureKeyFingerprint(ctx context.Context, repo *storage.Repo, key []byte) error {
	sum := sha256.Sum256(key)
	fingerprint := hex.EncodeToString(sum[:])

	stored, err := repo.Setting(ctx, keyFingerprintSetting)
	if errors.Is(err, storage.ErrNotFound) {
		return repo.SetSetting(ctx, keyFingerprintSetting, fingerprint)
	}
	if err != nil {
		return err
	}
	if stored != fingerprint {
		return errors.New("ключ шифрования не совпадает с базой: восстановите прежний ключ или создайте новую базу")
	}
	return nil
}

func fromTelegram(m *tgbotapi.Message) bot.Update {
	in := bot.Update{
		ChatID:   m.Chat.ID,
		UserID:   m.From.ID,
		UserName: strings.TrimSpace(m.From.FirstName + " " + m.From.LastName),
		Text:     m.Text,
	}
	if m.Contact != nil {
		in.Phone = m.Contact.PhoneNumber
	}
	return in
}

type telegramMessenger struct {
	api *tgbotapi.BotAPI
}

func (m *telegramMessenger) Send(chatID int64, text string, kb bot.Keyboard) error {
	msg := tgbotapi.NewMessage(chatID, text)
	if len(kb) > 0 {
		msg.ReplyMarkup = keyboardMarkup(kb)
	}
	_, err := m.api.Send(msg)
	return err
}

func keyboardMarkup(kb bot.Keyboard) tgbotapi.ReplyKeyboardMarkup {
	rows := make([][]tgbotapi.KeyboardButton, 0, len(kb))
	for _, row := range kb {
		buttons := make([]tgbotapi.KeyboardButton, 0, len(row))
		for _, b := range row {
			buttons = append(buttons, tgbotapi.KeyboardButton{
				Text:           b.Text,
				RequestContact: b.Contact,
			})
		}
		rows = append(rows, buttons)
	}
	return tgbotapi.ReplyKeyboardMarkup{
		Keyboard:       rows,
		ResizeKeyboard: true,
	}
}
