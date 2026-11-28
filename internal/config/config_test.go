package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Setenv(PasswordEnv, "secret")
	path := writeConfig(t, `
freshrss:
  url: https://rss.example.com/
  user: alice
database: forage.db
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.FreshRSS.URL != "https://rss.example.com" {
		t.Errorf("URL = %q, want trailing slash trimmed", cfg.FreshRSS.URL)
	}
	if cfg.FreshRSS.User != "alice" {
		t.Errorf("User = %q", cfg.FreshRSS.User)
	}
	if cfg.FreshRSS.Password != "secret" {
		t.Errorf("Password = %q", cfg.FreshRSS.Password)
	}
	if cfg.Database != "forage.db" {
		t.Errorf("Database = %q", cfg.Database)
	}
}

func TestLoadIgnoresPasswordInFile(t *testing.T) {
	t.Setenv(PasswordEnv, "")
	path := writeConfig(t, `
freshrss:
  url: https://rss.example.com
  user: alice
  password: from-file
database: forage.db
`)

	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), PasswordEnv) {
		t.Fatalf("expected missing %s error, got %v", PasswordEnv, err)
	}
}

func TestLoadMissingFields(t *testing.T) {
	t.Setenv(PasswordEnv, "secret")
	path := writeConfig(t, "freshrss: {}\n")

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error")
	}
	for _, field := range []string{"freshrss.url", "freshrss.user", "database"} {
		if !strings.Contains(err.Error(), field) {
			t.Errorf("error %q does not mention %s", err, field)
		}
	}
}
