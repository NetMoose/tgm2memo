package bot

import (
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:private-test-token")
	t.Setenv("TELEGRAM_CHAT_ID", "-1001234567890")
	t.Setenv("NOTES_DIR", "")
	config, err := loadConfig()
	if err != nil || config.chatID != -1001234567890 || config.notesDir != "/notes" || config.token != "123:private-test-token" {
		t.Fatal("valid configuration was not loaded with the default notes directory")
	}
	t.Setenv("NOTES_DIR", "/vault/inbox")
	config, err = loadConfig()
	if err != nil || config.notesDir != "/vault/inbox" {
		t.Fatal("configured notes directory was not loaded")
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
