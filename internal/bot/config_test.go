package bot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:private-test-token")
	t.Setenv("TELEGRAM_CHAT_ID", "-1001234567890")
	t.Setenv("NOTES_DIR", "")
	t.Setenv("RESOURCES_DIR", "")
	config, err := loadConfig()
	if err != nil || config.chatID != -1001234567890 || config.notesDir != "/notes" ||
		config.resourcesDir != "/resources" || config.token != "123:private-test-token" {
		t.Fatal("valid configuration was not loaded with the default directories")
	}
	t.Setenv("NOTES_DIR", "/vault/inbox")
	t.Setenv("RESOURCES_DIR", "/vault/_resources")
	config, err = loadConfig()
	if err != nil || config.notesDir != "/vault/inbox" || config.resourcesDir != "/vault/_resources" {
		t.Fatal("configured directories were not loaded")
	}

	for _, chatID := range []string{"", "0", "42", "-not-a-group-id", "-99999999999999999999"} {
		t.Setenv("TELEGRAM_CHAT_ID", chatID)
		_, err := loadConfig()
		if err == nil || !strings.Contains(err.Error(), "TELEGRAM_CHAT_ID") || strings.Contains(err.Error(), "private-test-token") {
			t.Errorf("chat ID %q was not rejected with a sanitized configuration error", chatID)
		}
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", " ")
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "TELEGRAM_BOT_TOKEN") {
		t.Fatal("blank token was not rejected")
	}
}

func TestRunRejectsMissingResourcesBeforePolling(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:private-test-token")
	t.Setenv("TELEGRAM_CHAT_ID", "-1001")
	t.Setenv("NOTES_DIR", t.TempDir())
	t.Setenv("RESOURCES_DIR", filepath.Join(t.TempDir(), "missing"))
	if err := Run(context.Background()); err == nil || !strings.Contains(err.Error(), "RESOURCES_DIR") ||
		strings.Contains(err.Error(), "private-test-token") {
		t.Fatalf("expected a sanitized resources directory error, got %v", err)
	}

	dir := t.TempDir()
	if err := checkResourcesDir(dir); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("expected no startup probe to remain, got %v, %v", entries, err)
	}
}
