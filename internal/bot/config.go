package bot

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

type config struct {
	token    string
	chatID   int64
	notesDir string
}

func loadConfig() (config, error) {
	token := strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN"))
	if token == "" {
		return config{}, errors.New("TELEGRAM_BOT_TOKEN is required")
	}

	chatID, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")), 10, 64)
	if err != nil || chatID >= 0 {
		return config{}, errors.New("TELEGRAM_CHAT_ID must be a negative Telegram group ID")
	}

	notesDir := os.Getenv("NOTES_DIR")
	if notesDir == "" {
		notesDir = "/notes"
	}
	return config{token: token, chatID: chatID, notesDir: notesDir}, nil
}
