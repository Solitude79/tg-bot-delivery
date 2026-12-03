package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"tg-bot-delivery/internal/orders"
	"tg-bot-delivery/internal/pricing"
)

// Hubs возвращает хабы в порядке добавления.
func (r *Repo) Hubs(ctx context.Context) ([]PVZ, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, city, address, kind, hours, map_url FROM pvz_points
		 WHERE kind = 'hub' AND is_active = 1 ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query hubs: %w", err)
	}
	defer rows.Close()

	var out []PVZ
	for rows.Next() {
		var p PVZ
		if err := rows.Scan(&p.ID, &p.City, &p.Address, &p.Kind, &p.Hours, &p.MapURL); err != nil {
			return nil, fmt.Errorf("scan hub: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// LocalPVZ возвращает наш пункт выдачи в городе N.
func (r *Repo) LocalPVZ(ctx context.Context) (PVZ, error) {
	var p PVZ
	err := r.db.QueryRowContext(ctx,
		`SELECT id, city, address, kind, hours, map_url FROM pvz_points
		 WHERE kind = 'local' AND is_active = 1 ORDER BY id LIMIT 1`).
		Scan(&p.ID, &p.City, &p.Address, &p.Kind, &p.Hours, &p.MapURL)
	if errors.Is(err, sql.ErrNoRows) {
		return PVZ{}, ErrNotFound
	}
	if err != nil {
		return PVZ{}, fmt.Errorf("query local pvz: %w", err)
	}
	return p, nil
}

// PVZByID возвращает пункт выдачи по id.
func (r *Repo) PVZByID(ctx context.Context, id int64) (PVZ, error) {
	var p PVZ
	err := r.db.QueryRowContext(ctx,
		`SELECT id, city, address, kind, hours, map_url FROM pvz_points WHERE id = ?`, id).
		Scan(&p.ID, &p.City, &p.Address, &p.Kind, &p.Hours, &p.MapURL)
	if errors.Is(err, sql.ErrNoRows) {
		return PVZ{}, ErrNotFound
	}
	if err != nil {
		return PVZ{}, fmt.Errorf("query pvz %d: %w", id, err)
	}
	return p, nil
}

// Setting возвращает значение настройки.
func (r *Repo) Setting(ctx context.Context, key string) (string, error) {
	var value string
	err := r.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("query setting %q: %w", key, err)
	}
	return value, nil
}

// SetSetting сохраняет настройку.
func (r *Repo) SetSetting(ctx context.Context, key, value string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("set setting %q: %w", key, err)
	}
	return nil
}

// CreateUser регистрирует пользователя по telegram_id.
func (r *Repo) CreateUser(ctx context.Context, telegramID int64, name, phone string) (*User, error) {
	now := nowString()
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO users (telegram_id, name, phone, role, created_at) VALUES (?, ?, ?, 'client', ?)`,
		telegramID, name, phone, now)
	if err != nil {
		if classifyUserError(err) == ErrConflict {
			return nil, ErrConflict
		}
		return nil, fmt.Errorf("create user: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &User{
		ID:         id,
		TelegramID: telegramID,
		Name:       name,
		Phone:      phone,
		Role:       "client",
		CreatedAt:  parseTime(now),
	}, nil
}

func classifyUserError(err error) error {
	if strings.Contains(strings.ToLower(err.Error()), "unique constraint failed") {
		return ErrConflict
	}
	return err
}

// UserByTelegramID ищет пользователя по telegram_id.
func (r *Repo) UserByTelegramID(ctx context.Context, telegramID int64) (*User, error) {
	var u User
	var created string
	err := r.db.QueryRowContext(ctx,
		`SELECT id, telegram_id, name, phone, role, created_at FROM users WHERE telegram_id = ?`, telegramID).
		Scan(&u.ID, &u.TelegramID, &u.Name, &u.Phone, &u.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query user %d: %w", telegramID, err)
	}
	u.CreatedAt = parseTime(created)
	return &u, nil
}

// UserByID ищет пользователя по внутреннему id.
func (r *Repo) UserByID(ctx context.Context, id int64) (*User, error) {
	var u User
	var created string
	err := r.db.QueryRowContext(ctx,
		`SELECT id, telegram_id, name, phone, role, created_at FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.TelegramID, &u.Name, &u.Phone, &u.Role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query user %d: %w", id, err)
	}
	u.CreatedAt = parseTime(created)
	return &u, nil
}

// UpsertUser возвращает существующего пользователя или создаёт нового.
func (r *Repo) UpsertUser(ctx context.Context, telegramID int64, name, phone string) (*User, error) {
	u, err := r.UserByTelegramID(ctx, telegramID)
	if err == nil {
		return u, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	return r.CreateUser(ctx, telegramID, name, phone)
}

// CreateOrder создаёт заявку и первую запись журнала.
func (r *Repo) CreateOrder(ctx context.Context, p CreateOrderParams) (*Order, error) {
	now := nowString()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO orders (public_code, user_id, marketplace, hub_id, marketplace_order_no,
		 status, pickup_code_enc, pickup_code_hash, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.PublicCode, p.UserID, p.Marketplace, p.HubID, p.MarketplaceOrderNo,
		string(p.Status), p.PickupCodeEnc, p.PickupCodeHash, now, now)
	if err != nil {
		return nil, classifyOrderError(err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO order_events (order_id, from_status, to_status, actor, comment, created_at)
		 VALUES (?, '', ?, 'client', '', ?)`, id, string(p.Status), now); err != nil {
		return nil, fmt.Errorf("insert order event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return r.OrderByID(ctx, id)
}

// OrderByID возвращает заявку по внутреннему id.
func (r *Repo) OrderByID(ctx context.Context, id int64) (*Order, error) {
	return r.scanOrder(r.db.QueryRowContext(ctx, orderSelect+` WHERE id = ?`, id))
}

// OrderByPublicCode возвращает заявку по публичному коду.
func (r *Repo) OrderByPublicCode(ctx context.Context, code string) (*Order, error) {
	return r.scanOrder(r.db.QueryRowContext(ctx, orderSelect+` WHERE public_code = ?`, code))
}

const orderSelect = `SELECT id, public_code, user_id, marketplace, hub_id, marketplace_order_no,
	status, category, price_kopecks, paid, payment_method, pickup_code_enc, pickup_code_hash,
	storage_deadline, created_at, updated_at, picked_at, ready_at, issued_at FROM orders`

func (r *Repo) scanOrder(row *sql.Row) (*Order, error) {
	var o Order
	var status, category, paymentMethod string
	var paid int
	var storageDeadline, pickedAt, readyAt, issuedAt sql.NullString
	var createdAt, updatedAt string

	err := row.Scan(&o.ID, &o.PublicCode, &o.UserID, &o.Marketplace, &o.HubID,
		&o.MarketplaceOrderNo, &status, &category, &o.PriceKopecks, &paid, &paymentMethod,
		&o.PickupCodeEnc, &o.PickupCodeHash, &storageDeadline, &createdAt, &updatedAt,
		&pickedAt, &readyAt, &issuedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("scan order: %w", err)
	}

	o.Status = orders.Status(status)
	o.Category = pricing.Category(category)
	o.Paid = paid != 0
	o.PaymentMethod = paymentMethod
	o.StorageDeadline = parseNullTime(storageDeadline)
	o.CreatedAt = parseTime(createdAt)
	o.UpdatedAt = parseTime(updatedAt)
	o.PickedAt = parseNullTime(pickedAt)
	o.ReadyAt = parseNullTime(readyAt)
	o.IssuedAt = parseNullTime(issuedAt)
	return &o, nil
}

func (r *Repo) queryOrders(ctx context.Context, query string, args ...any) ([]Order, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query orders: %w", err)
	}
	defer rows.Close()

	var out []Order
	for rows.Next() {
		var o Order
		var status, category, paymentMethod string
		var paid int
		var storageDeadline, pickedAt, readyAt, issuedAt sql.NullString
		var createdAt, updatedAt string

		if err := rows.Scan(&o.ID, &o.PublicCode, &o.UserID, &o.Marketplace, &o.HubID,
			&o.MarketplaceOrderNo, &status, &category, &o.PriceKopecks, &paid, &paymentMethod,
			&o.PickupCodeEnc, &o.PickupCodeHash, &storageDeadline, &createdAt, &updatedAt,
			&pickedAt, &readyAt, &issuedAt); err != nil {
			return nil, fmt.Errorf("scan order row: %w", err)
		}

		o.Status = orders.Status(status)
		o.Category = pricing.Category(category)
		o.Paid = paid != 0
		o.PaymentMethod = paymentMethod
		o.StorageDeadline = parseNullTime(storageDeadline)
		o.CreatedAt = parseTime(createdAt)
		o.UpdatedAt = parseTime(updatedAt)
		o.PickedAt = parseNullTime(pickedAt)
		o.ReadyAt = parseNullTime(readyAt)
		o.IssuedAt = parseNullTime(issuedAt)
		out = append(out, o)
	}
	return out, rows.Err()
}

// OrdersByUser возвращает заявки клиента, новые сверху.
func (r *Repo) OrdersByUser(ctx context.Context, userID int64) ([]Order, error) {
	return r.queryOrders(ctx, orderSelect+` WHERE user_id = ? ORDER BY id DESC`, userID)
}

// OrdersByStatus возвращает заявки в заданном статусе, старые сверху.
func (r *Repo) OrdersByStatus(ctx context.Context, status orders.Status) ([]Order, error) {
	return r.queryOrders(ctx, orderSelect+` WHERE status = ? ORDER BY id`, string(status))
}

// ActiveOrdersByUser возвращает незакрытые заявки клиента.
func (r *Repo) ActiveOrdersByUser(ctx context.Context, userID int64) ([]Order, error) {
	return r.queryOrders(ctx, orderSelect+` WHERE user_id = ? AND status NOT IN ('issued', 'cancelled', 'returning') ORDER BY id DESC`, userID)
}

// UpdateStatus меняет статус заявки, проверяя допустимость перехода.
func (r *Repo) UpdateStatus(ctx context.Context, orderID int64, from, to orders.Status, actor, comment string) error {
	if !orders.CanTransition(from, to) {
		return orders.ErrInvalidTransition
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := nowString()
	extra := ""
	args := []any{string(to), now}
	switch to {
	case orders.InTransit:
		extra = ", picked_at = ?"
		args = append(args, now)
	case orders.Ready:
		extra = ", ready_at = ?"
		args = append(args, now)
	case orders.Issued:
		extra = ", issued_at = ?"
		args = append(args, now)
	}
	args = append(args, orderID, string(from))

	res, err := tx.ExecContext(ctx,
		`UPDATE orders SET status = ?, updated_at = ?`+extra+` WHERE id = ? AND status = ?`, args...)
	if err != nil {
		return fmt.Errorf("update order status: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrStatusConflict
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO order_events (order_id, from_status, to_status, actor, comment, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`, orderID, string(from), string(to), actor, comment, now); err != nil {
		return fmt.Errorf("insert order event: %w", err)
	}

	return tx.Commit()
}

// Events возвращает журнал статусов заявки.
func (r *Repo) Events(ctx context.Context, orderID int64) ([]Event, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, order_id, from_status, to_status, actor, comment, created_at
		 FROM order_events WHERE order_id = ? ORDER BY id`, orderID)
	if err != nil {
		return nil, fmt.Errorf("query events: %w", err)
	}
	defer rows.Close()

	var out []Event
	for rows.Next() {
		var e Event
		var created string
		if err := rows.Scan(&e.ID, &e.OrderID, &e.FromStatus, &e.ToStatus, &e.Actor, &e.Comment, &created); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.CreatedAt = parseTime(created)
		out = append(out, e)
	}
	return out, rows.Err()
}
