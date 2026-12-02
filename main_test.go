package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	t.Cleanup(func() {
		if had {
			_ = os.Setenv(key, old)
			return
		}
		_ = os.Unsetenv(key)
	})
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func TestLoadEnvReadsFile(t *testing.T) {
	unsetEnv(t, "BOT_TOKEN")
	path := writeEnvFile(t, "BOT_TOKEN=from-file\n")

	if err := loadEnv(path); err != nil {
		t.Fatalf("loadEnv: %v", err)
	}

	if got := os.Getenv("BOT_TOKEN"); got != "from-file" {
		t.Errorf("BOT_TOKEN = %q, want %q", got, "from-file")
	}
}

func TestLoadEnvDoesNotOverrideExisting(t *testing.T) {
	t.Setenv("BOT_TOKEN", "from-real-env")
	path := writeEnvFile(t, "BOT_TOKEN=from-file\n")

	if err := loadEnv(path); err != nil {
		t.Fatalf("loadEnv: %v", err)
	}

	if got := os.Getenv("BOT_TOKEN"); got != "from-real-env" {
		t.Errorf("BOT_TOKEN = %q, want %q", got, "from-real-env")
	}
}

func TestLoadEnvMissingFileIsOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.env")
	if err := loadEnv(path); err != nil {
		t.Errorf("loadEnv(missing file) = %v, want nil", err)
	}
}

func TestReplyAlwaysGreets(t *testing.T) {
	cases := []string{"привет", "/start", "", "купить хлеб", "🙂"}
	for _, in := range cases {
		if got := Reply(in); got != "Привет!" {
			t.Errorf("Reply(%q) = %q, want %q", in, got, "Привет!")
		}
	}
}
