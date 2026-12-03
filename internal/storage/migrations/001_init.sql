CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    telegram_id INTEGER NOT NULL UNIQUE,
    name TEXT NOT NULL DEFAULT '',
    phone TEXT NOT NULL DEFAULT '',
    role TEXT NOT NULL DEFAULT 'client',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pvz_points (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    city TEXT NOT NULL,
    address TEXT NOT NULL,
    kind TEXT NOT NULL,
    hours TEXT NOT NULL DEFAULT '',
    map_url TEXT NOT NULL DEFAULT '',
    is_active INTEGER NOT NULL DEFAULT 1,
    UNIQUE (city, address, kind)
);

CREATE TABLE IF NOT EXISTS orders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    public_code TEXT NOT NULL,
    user_id INTEGER NOT NULL REFERENCES users(id),
    marketplace TEXT NOT NULL,
    hub_id INTEGER NOT NULL REFERENCES pvz_points(id),
    marketplace_order_no TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT '',
    price_kopecks INTEGER NOT NULL DEFAULT 0,
    paid INTEGER NOT NULL DEFAULT 0,
    payment_method TEXT NOT NULL DEFAULT '',
    pickup_code_enc TEXT NOT NULL,
    pickup_code_hash TEXT NOT NULL,
    storage_deadline TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    picked_at TEXT,
    ready_at TEXT,
    issued_at TEXT
);

CREATE TABLE IF NOT EXISTS order_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    order_id INTEGER NOT NULL REFERENCES orders(id),
    from_status TEXT NOT NULL,
    to_status TEXT NOT NULL,
    actor TEXT NOT NULL,
    comment TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_orders_public_code ON orders(public_code);
CREATE UNIQUE INDEX IF NOT EXISTS idx_orders_active_pickup ON orders(pickup_code_hash) WHERE status NOT IN ('issued', 'cancelled', 'returning');
CREATE INDEX IF NOT EXISTS idx_orders_user ON orders(user_id);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status);
CREATE INDEX IF NOT EXISTS idx_order_events_order ON order_events(order_id);

INSERT OR IGNORE INTO pvz_points (city, address, kind, hours, map_url) VALUES
    ('M', 'ул. Ленина, 120', 'hub', '', ''),
    ('M', 'ул. Московская, 30', 'hub', '', ''),
    ('N', 'ул. Сталина, 60', 'local', '10:00–19:00', '');

INSERT OR IGNORE INTO settings (key, value) VALUES
    ('storage_days', '14'),
    ('trips_mode', 'on_demand');
