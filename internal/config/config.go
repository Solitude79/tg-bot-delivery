package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

const (
	defaultDBName = "bot.db"
	defaultTZ     = "Europe/Moscow"
	keySize       = 32
)

// Config — настройки приложения.
type Config struct {
	BotToken  string
	DBPath    string
	SecretKey []byte
	KeySource string
	AdminIDs  map[int64]bool
	Location  *time.Location
}

// IsAdmin сообщает, имеет ли пользователь доступ к админ-экранам.
func (c *Config) IsAdmin(telegramID int64) bool {
	return c.AdminIDs[telegramID]
}

// Load собирает настройки из переменных окружения.
func Load(getenv func(string) string) (*Config, error) {
	token := strings.TrimSpace(getenv("BOT_TOKEN"))
	if token == "" {
		return nil, errors.New("BOT_TOKEN не задан")
	}

	dataDir := strings.TrimSpace(getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = "data"
	}

	dbPath := strings.TrimSpace(getenv("DB_PATH"))
	if dbPath == "" {
		dbPath = filepath.Join(dataDir, defaultDBName)
	}

	key, source, err := loadSecretKey(getenv("ENCRYPTION_KEY"), filepath.Join(dataDir, "secret.key"))
	if err != nil {
		return nil, err
	}

	admins, err := parseAdminIDs(getenv("ADMIN_IDS"))
	if err != nil {
		return nil, err
	}

	loc, err := loadLocation(getenv("TZ"))
	if err != nil {
		return nil, err
	}

	return &Config{
		BotToken:  token,
		DBPath:    dbPath,
		SecretKey: key,
		KeySource: source,
		AdminIDs:  admins,
		Location:  loc,
	}, nil
}

func loadSecretKey(value, path string) ([]byte, string, error) {
	value = strings.TrimSpace(value)
	if value != "" {
		key, err := decodeKey(value)
		if err != nil {
			return nil, "", fmt.Errorf("ENCRYPTION_KEY: %w", err)
		}
		return key, "env", nil
	}

	if raw, err := os.ReadFile(path); err == nil {
		if len(raw) != keySize {
			return nil, "", fmt.Errorf("файл ключа %s повреждён: %d байт вместо %d", path, len(raw), keySize)
		}
		return raw, "file", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", fmt.Errorf("read secret key: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, "", fmt.Errorf("create data dir: %w", err)
	}

	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, "", fmt.Errorf("generate secret key: %w", err)
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, "", fmt.Errorf("write secret key: %w", err)
	}
	return key, "generated", nil
}

func decodeKey(value string) ([]byte, error) {
	if key, err := hex.DecodeString(value); err == nil && len(key) == keySize {
		return key, nil
	}
	if key, err := base64.StdEncoding.DecodeString(value); err == nil && len(key) == keySize {
		return key, nil
	}
	return nil, fmt.Errorf("нужно %d байт в hex или base64", keySize)
}

func parseAdminIDs(value string) (map[int64]bool, error) {
	out := make(map[int64]bool)
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ADMIN_IDS: %q — не число", part)
		}
		out[id] = true
	}
	return out, nil
}

func loadLocation(name string) (*time.Location, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = defaultTZ
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("TZ %q: %w", name, err)
	}
	return loc, nil
}
