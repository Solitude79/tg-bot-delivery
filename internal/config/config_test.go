package config

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadRequiresToken(t *testing.T) {
	_, err := Load(env(map[string]string{"DATA_DIR": t.TempDir()}))
	if err == nil {
		t.Fatal("Load without BOT_TOKEN: expected error")
	}
}

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load(env(map[string]string{
		"BOT_TOKEN": "token",
		"DATA_DIR":  dir,
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DBPath != filepath.Join(dir, "bot.db") {
		t.Errorf("DBPath = %q", cfg.DBPath)
	}
	if cfg.Location.String() != "Europe/Moscow" {
		t.Errorf("Location = %q, want Europe/Moscow", cfg.Location)
	}
	if len(cfg.SecretKey) != 32 {
		t.Errorf("len(SecretKey) = %d, want 32", len(cfg.SecretKey))
	}
}

func TestSecretKeyPersists(t *testing.T) {
	dir := t.TempDir()
	first, err := Load(env(map[string]string{"BOT_TOKEN": "token", "DATA_DIR": dir}))
	if err != nil {
		t.Fatalf("Load first: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatalf("secret.key not created: %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("len(secret.key) = %d, want 32", len(raw))
	}

	second, err := Load(env(map[string]string{"BOT_TOKEN": "token", "DATA_DIR": dir}))
	if err != nil {
		t.Fatalf("Load second: %v", err)
	}
	if string(first.SecretKey) != string(second.SecretKey) {
		t.Error("secret key changed between loads")
	}
}

func TestKeySource(t *testing.T) {
	dir := t.TempDir()
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}

	generated, err := Load(env(map[string]string{"BOT_TOKEN": "token", "DATA_DIR": dir}))
	if err != nil {
		t.Fatalf("Load generated: %v", err)
	}
	if generated.KeySource != "generated" {
		t.Errorf("KeySource = %q, want generated", generated.KeySource)
	}

	fromFile, err := Load(env(map[string]string{"BOT_TOKEN": "token", "DATA_DIR": dir}))
	if err != nil {
		t.Fatalf("Load file: %v", err)
	}
	if fromFile.KeySource != "file" {
		t.Errorf("KeySource = %q, want file", fromFile.KeySource)
	}

	fromEnv, err := Load(env(map[string]string{
		"BOT_TOKEN":      "token",
		"DATA_DIR":       dir,
		"ENCRYPTION_KEY": hex.EncodeToString(generated.SecretKey),
	}))
	if err != nil {
		t.Fatalf("Load env: %v", err)
	}
	if fromEnv.KeySource != "env" {
		t.Errorf("KeySource = %q, want env", fromEnv.KeySource)
	}
}

func TestSecretKeyCorruptFileFails(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secret.key"), []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(env(map[string]string{"BOT_TOKEN": "token", "DATA_DIR": dir})); err == nil {
		t.Fatal("corrupt secret.key: expected error")
	}
}

func TestSecretKeyFromEnv(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	cfg, err := Load(env(map[string]string{
		"BOT_TOKEN":      "token",
		"DATA_DIR":       t.TempDir(),
		"ENCRYPTION_KEY": hex.EncodeToString(key),
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if string(cfg.SecretKey) != string(key) {
		t.Error("SecretKey does not match ENCRYPTION_KEY")
	}
}

func TestSecretKeyFromEnvInvalid(t *testing.T) {
	_, err := Load(env(map[string]string{
		"BOT_TOKEN":      "token",
		"DATA_DIR":       t.TempDir(),
		"ENCRYPTION_KEY": "too-short",
	}))
	if err == nil {
		t.Fatal("invalid ENCRYPTION_KEY: expected error")
	}
}

func TestAdminIDs(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"BOT_TOKEN": "token",
		"DATA_DIR":  t.TempDir(),
		"ADMIN_IDS": " 42, 777 ,",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.IsAdmin(42) || !cfg.IsAdmin(777) {
		t.Errorf("admins = %v, want 42 and 777", cfg.AdminIDs)
	}
	if cfg.IsAdmin(1) {
		t.Error("user 1 must not be admin")
	}
}

func TestAdminIDsInvalid(t *testing.T) {
	_, err := Load(env(map[string]string{
		"BOT_TOKEN": "token",
		"DATA_DIR":  t.TempDir(),
		"ADMIN_IDS": "42,abc",
	}))
	if err == nil {
		t.Fatal("invalid ADMIN_IDS: expected error")
	}
}

func TestTimezone(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"BOT_TOKEN": "token",
		"DATA_DIR":  t.TempDir(),
		"TZ":        "Asia/Novosibirsk",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Location.String() != "Asia/Novosibirsk" {
		t.Errorf("Location = %q", cfg.Location)
	}

	if _, err := Load(env(map[string]string{
		"BOT_TOKEN": "token",
		"DATA_DIR":  t.TempDir(),
		"TZ":        "Nowhere/Unknown",
	})); err == nil {
		t.Fatal("invalid TZ: expected error")
	}
}
