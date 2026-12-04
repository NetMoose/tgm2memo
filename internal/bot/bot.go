package bot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/NetMoose/tgm2memo/internal/obsidian"
	"github.com/go-telegram/bot/models"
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

	client := telegramClient{
		http: &http.Client{
			Timeout: pollTimeout + 15*time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		endpoint: "https://api.telegram.org/bot" + url.PathEscape(config.token) + "/getUpdates",
	}
	poll := poller{
		client: client,
		chatID: config.chatID,
		save: func(message *models.Message) error {
			content := obsidian.RenderNote(message)
			if content == "" {
				return nil
			}
			return saveNote(config.notesDir, message, content)
		},
	}
	slog.Info("receiving Telegram messages", "chat_id", config.chatID, "notes_dir", config.notesDir)
	return poll.run(ctx)
}
