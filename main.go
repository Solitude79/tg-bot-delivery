package main

import (
	"errors"
	"io/fs"
	"log"
	"os"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"
)

// Reply возвращает ответ бота на любое входящее сообщение.
func Reply(text string) string {
	return "Привет!"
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

func main() {
	if err := loadEnv(".env"); err != nil {
		log.Printf("не удалось прочитать .env: %v", err)
	}

	token := os.Getenv("BOT_TOKEN")
	if token == "" {
		log.Fatal("BOT_TOKEN не задан: получите токен у @BotFather и задайте переменную окружения")
	}

	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Fatalf("не удалось подключиться к Telegram: %v", err)
	}
	log.Printf("бот запущен: @%s", bot.Self.UserName)

	updateConfig := tgbotapi.NewUpdate(0)
	updateConfig.Timeout = 30

	for update := range bot.GetUpdatesChan(updateConfig) {
		if update.Message == nil {
			continue
		}

		msg := tgbotapi.NewMessage(update.Message.Chat.ID, Reply(update.Message.Text))
		if _, err := bot.Send(msg); err != nil {
			log.Printf("не удалось отправить сообщение: %v", err)
		}
	}
}
