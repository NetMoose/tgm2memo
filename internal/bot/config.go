package bot

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type config struct {
	token        string
	chatID       int64
	notesDir     string
	resourcesDir string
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
	resourcesDir := os.Getenv("RESOURCES_DIR")
	if resourcesDir == "" {
		resourcesDir = "/resources"
	}
	return config{token: token, chatID: chatID, notesDir: notesDir, resourcesDir: resourcesDir}, nil
}

func checkResourcesDir(dir string) error {
	probe, err := os.CreateTemp(dir, ".tgm2memo-check-*")
	if err != nil {
		return fmt.Errorf("RESOURCES_DIR is not writable: %w", err)
	}
	if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
		return fmt.Errorf("RESOURCES_DIR write check: %w", err)
	}
	return nil
}
