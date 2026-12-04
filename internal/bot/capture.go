package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"
)

type poller struct {
	client telegramClient
	chatID int64
	save   func(*models.Message) error

	offset      int64
	offsetSince time.Time
}

func (poll *poller) pollOnce(ctx context.Context, now time.Time) error {
	// A stale offset could acknowledge an unrelated update if Telegram
	// restarts its numbering after a week without updates.
	if now.Sub(poll.offsetSince) >= 24*time.Hour {
		poll.offset = 0
	}

	updates, err := poll.client.getUpdates(ctx, poll.offset)
	if err != nil {
		return err
	}
	poll.offset = 0
	slices.SortFunc(updates, func(left, right models.Update) int {
		return cmp.Compare(left.ID, right.ID)
	})
	for _, update := range updates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if update.ID <= 0 || update.ID == math.MaxInt64 {
			return errors.New("Telegram returned an invalid update ID")
		}
		message := update.Message
		if message != nil && message.ID > 0 && message.Chat.ID == poll.chatID &&
			(message.Chat.Type == models.ChatTypeGroup || message.Chat.Type == models.ChatTypeSupergroup) {
			if err := poll.save(message); err != nil {
				return fmt.Errorf("save update %d: %w", update.ID, err)
			}
		}
		poll.offset = update.ID + 1
		poll.offsetSince = now
	}
	return nil
}

func (poll *poller) run(ctx context.Context) error {
	delay := time.Second
	for ctx.Err() == nil {
		err := poll.pollOnce(ctx, time.Now())
		if err == nil {
			delay = time.Second
			continue
		}
		if ctx.Err() != nil {
			return nil
		}

		wait := delay
		var apiError *telegramError
		if errors.As(err, &apiError) {
			if apiError.code >= 400 && apiError.code < 500 &&
				apiError.code != http.StatusRequestTimeout && apiError.code != http.StatusTooManyRequests {
				return apiError
			}
			wait = max(wait, apiError.retryAfter)
		}

		slog.Warn("poll retry", "error", err, "delay", wait)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
			delay = min(2*delay, 30*time.Second)
		}
	}
	return nil
}

func saveNote(dir string, message *models.Message, content string) error {
	prefix := time.Unix(int64(message.Date), 0).UTC().Format(time.DateOnly) + "_"
	suffix := fmt.Sprintf("_%d.md", message.ID)
	chatID := strconv.FormatInt(message.Chat.ID, 10)
	title := fileTitle(message.Chat.Title)
	if title == "" {
		title = chatID
	}
	name := prefix + title + suffix
	target := filepath.Join(dir, name)

	info, err := os.Lstat(target)
	switch {
	case err == nil && info.Mode().IsRegular():
		return nil
	case err == nil:
		return fmt.Errorf("note %q exists and is not a regular file", name)
	case !errors.Is(err, os.ErrNotExist):
		return err
	}

	// Each output folder belongs to one Telegram group. Ignore the title
	// when looking for its existing note, since the group can be renamed.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		candidate, hasPrefix := strings.CutPrefix(entry.Name(), prefix)
		label, hasSuffix := strings.CutSuffix(candidate, suffix)
		if !hasPrefix || !hasSuffix || label == "" || !entry.Type().IsRegular() {
			continue
		}
		if label == chatID || !isLegacyChatID(label) {
			return nil
		}
	}

	temp, err := os.CreateTemp(dir, ".tgm2memo-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())

	_, writeErr := temp.WriteString(content)
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

func isLegacyChatID(label string) bool {
	id, err := strconv.ParseInt(label, 10, 64)
	return err == nil && id < 0
}

func fileTitle(title string) string {
	var safe strings.Builder
	for _, char := range strings.TrimSpace(title) {
		if unicode.IsControl(char) || strings.ContainsRune(`<>:"/\|?*`, char) {
			char = '_'
		}
		if safe.Len()+utf8.RuneLen(char) > 120 {
			break
		}
		safe.WriteRune(char)
	}
	label := strings.Trim(safe.String(), " ._")
	if isLegacyChatID(label) {
		// Keep numeric titles distinct from the original chat ID naming scheme.
		return "Группа " + label
	}
	return label
}
