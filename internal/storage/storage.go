package storage

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"tg-bot-delivery/internal/orders"
	"tg-bot-delivery/internal/pricing"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

var (
	ErrNotFound            = errors.New("not found")
	ErrConflict            = errors.New("conflict")
	ErrDuplicateActiveCode = errors.New("duplicate active pickup code")
	ErrDuplicatePublicCode = errors.New("duplicate public code")
	ErrStatusConflict      = errors.New("status conflict")
)

// Repo — доступ к базе данных.
type Repo struct {
	db *sql.DB
}

// User — клиент или сотрудник.
type User struct {
	ID         int64
	TelegramID int64
	Name       string
	Phone      string
	Role       string
	CreatedAt  time.Time
}

// PVZ — пункт выдачи (хаб или наш).
type PVZ struct {
	ID      int64
	City    string
	Address string
	Kind    string
	Hours   string
	MapURL  string
}

// Order — заявка на доставку.
type Order struct {
	ID                 int64
	PublicCode         string
	UserID             int64
	Marketplace        string
	HubID              int64
	MarketplaceOrderNo string
	Status             orders.Status
	Category           pricing.Category
	PriceKopecks       int64
	Paid               bool
	PaymentMethod      string
	PickupCodeEnc      string
	PickupCodeHash     string
	StorageDeadline    *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
	PickedAt           *time.Time
	ReadyAt            *time.Time
	IssuedAt           *time.Time
}

// Event — запись журнала статусов.
type Event struct {
	ID         int64
	OrderID    int64
	FromStatus string
	ToStatus   string
	Actor      string
	Comment    string
	CreatedAt  time.Time
}

// CreateOrderParams — данные для создания заявки.
type CreateOrderParams struct {
	PublicCode         string
	UserID             int64
	Marketplace        string
	HubID              int64
	MarketplaceOrderNo string
	PickupCodeEnc      string
	PickupCodeHash     string
	Status             orders.Status
}

// Open открывает базу и применяет миграции.
func Open(path string) (*Repo, error) {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	dsn := "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	// WAL ускоряет работу, но может быть недоступен на некоторых ФС.
	_, _ = db.Exec("PRAGMA journal_mode = WAL")

	repo := &Repo{db: db}
	if err := repo.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return repo, nil
}

// Close закрывает базу.
func (r *Repo) Close() error {
	return r.db.Close()
}

func (r *Repo) migrate() error {
	if _, err := r.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	sort.Strings(names)

	for _, name := range names {
		version, err := migrationVersion(name)
		if err != nil {
			return err
		}

		var applied int
		if err := r.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, version).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if applied > 0 {
			continue
		}

		script, err := migrationFS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		tx, err := r.db.Begin()
		if err != nil {
			return err
		}
		for _, stmt := range splitSQL(string(script)) {
			if _, err := tx.Exec(stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("migration %s: %w", name, err)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, nowString()); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func migrationVersion(name string) (int, error) {
	base := strings.TrimSuffix(filepath.Base(name), ".sql")
	num := strings.SplitN(base, "_", 2)[0]
	version, err := strconv.Atoi(num)
	if err != nil {
		return 0, fmt.Errorf("bad migration name %q: %w", name, err)
	}
	return version, nil
}

func splitSQL(script string) []string {
	var out []string
	for _, part := range strings.Split(script, ";") {
		if stmt := strings.TrimSpace(part); stmt != "" {
			out = append(out, stmt)
		}
	}
	return out
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func parseNullTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t := parseTime(v.String)
	return &t
}

func classifyOrderError(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "unique constraint failed") {
		switch {
		case strings.Contains(msg, "pickup_code_hash"):
			return ErrDuplicateActiveCode
		case strings.Contains(msg, "public_code"):
			return ErrDuplicatePublicCode
		default:
			return ErrConflict
		}
	}
	return err
}
