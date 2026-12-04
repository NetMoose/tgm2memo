package bot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"time"
)

// Run reads the environment and polls the configured Telegram group until ctx ends.
func Run(ctx context.Context) error {
	config, err := loadConfig()
	if err != nil {
		return err
	}
	info, err := os.Stat(config.notesDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("NOTES_DIR must be a directory")
	}
	if err := checkResourcesDir(config.resourcesDir); err != nil {
		return err
	}

	client := telegramClient{
		http: &http.Client{
			Timeout: pollTimeout + 15*time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		endpoint: "https://api.telegram.org/bot" + url.PathEscape(config.token) + "/getUpdates",
	}
	capture := noteCapture{client: client, notesDir: config.notesDir, resourcesDir: config.resourcesDir}
	poll := poller{client: client, chatID: config.chatID, save: capture.save, saveAlbum: capture.saveAlbum}
	slog.Info("receiving Telegram messages", "chat_id", config.chatID, "notes_dir", config.notesDir)
	return poll.run(ctx)
}
