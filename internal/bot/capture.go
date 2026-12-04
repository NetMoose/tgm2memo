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
	client    telegramClient
	chatID    int64
	save      func(context.Context, *models.Message) error
	saveAlbum func(context.Context, []*models.Message) error

	offset      int64
	offsetSince time.Time
	completed   map[int64]struct{}
	albums      map[string]*pendingAlbum
}

const albumQuietPeriod = 3 * time.Second

type pendingAlbum struct {
	firstUpdateID int64
	lastArrival   time.Time
	messages      map[int]*models.Message
	updates       map[int64]struct{}
}

func (poll *poller) pollOnce(ctx context.Context, now time.Time) error {
	// A stale offset could acknowledge an unrelated update if Telegram
	// restarts its numbering after a week without updates.
	if now.Sub(poll.offsetSince) >= 24*time.Hour {
		poll.offset = 0
		clear(poll.completed)
		if !poll.offsetSince.IsZero() {
			clear(poll.albums)
		}
		poll.offsetSince = now
	}

	timeout := pollTimeout
	if len(poll.albums) != 0 {
		timeout = 0
	}
	requestedOffset := poll.offset
	start := time.Now()
	updates, err := poll.client.getUpdatesWithTimeout(ctx, requestedOffset, timeout)
	if err != nil {
		return err
	}
	now = now.Add(time.Since(start))
	if poll.completed == nil {
		poll.completed = make(map[int64]struct{})
	}
	for id := range poll.completed {
		if id < requestedOffset {
			delete(poll.completed, id)
		}
	}
	slices.SortFunc(updates, func(left, right models.Update) int {
		return cmp.Compare(left.ID, right.ID)
	})
	for _, update := range updates {
		if update.ID <= 0 || update.ID == math.MaxInt64 {
			return errors.New("Telegram returned an invalid update ID")
		}
	}
	defer func() {
		poll.offset = 0
		if len(updates) > 0 {
			poll.offset = requestedOffset
		}
		for _, update := range updates {
			if _, done := poll.completed[update.ID]; !done {
				break
			}
			poll.offset = max(poll.offset, update.ID+1)
			poll.offsetSince = now
		}
	}()
	for _, update := range updates {
		if _, done := poll.completed[update.ID]; !done && poll.isAlbumPart(update.Message) {
			poll.collectPhoto(update.Message, update.ID, now)
		}
	}
	if err := poll.flushAlbums(ctx, now); err != nil {
		return err
	}
	for _, update := range updates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, done := poll.completed[update.ID]; done {
			continue
		}
		message := update.Message
		if !poll.accepts(message) {
			poll.completed[update.ID] = struct{}{}
			continue
		}
		if poll.isAlbumPart(message) {
			continue
		}
		if err := poll.save(ctx, message); err != nil {
			return fmt.Errorf("save update %d: %w", update.ID, err)
		}
		poll.completed[update.ID] = struct{}{}
	}
	return nil
}

func (poll *poller) accepts(message *models.Message) bool {
	return message != nil && message.ID > 0 && message.Chat.ID == poll.chatID &&
		(message.Chat.Type == models.ChatTypeGroup || message.Chat.Type == models.ChatTypeSupergroup)
}

func (poll *poller) isAlbumPart(message *models.Message) bool {
	return poll.saveAlbum != nil && poll.accepts(message) &&
		message.MediaGroupID != "" && len(message.Photo) > 0
}

func (poll *poller) collectPhoto(message *models.Message, updateID int64, now time.Time) {
	if poll.albums == nil {
		poll.albums = make(map[string]*pendingAlbum)
	}
	album := poll.albums[message.MediaGroupID]
	if album == nil {
		album = &pendingAlbum{firstUpdateID: updateID, messages: make(map[int]*models.Message), updates: make(map[int64]struct{})}
		poll.albums[message.MediaGroupID] = album
	}
	if _, seen := album.messages[message.ID]; !seen {
		album.messages[message.ID] = message
		album.lastArrival = now
	}
	album.updates[updateID] = struct{}{}
}

func (poll *poller) flushAlbums(ctx context.Context, now time.Time) error {
	var ready []string
	for group, album := range poll.albums {
		if now.Sub(album.lastArrival) >= albumQuietPeriod {
			ready = append(ready, group)
		}
	}
	slices.SortFunc(ready, func(left, right string) int {
		return cmp.Compare(poll.albums[left].firstUpdateID, poll.albums[right].firstUpdateID)
	})
	for _, group := range ready {
		album := poll.albums[group]
		photos := make([]*models.Message, 0, len(album.messages))
		for _, message := range album.messages {
			photos = append(photos, message)
		}
		slices.SortFunc(photos, func(left, right *models.Message) int {
			return cmp.Compare(left.ID, right.ID)
		})
		if err := poll.saveAlbum(ctx, photos); err != nil {
			return fmt.Errorf("save album at update %d: %w", album.firstUpdateID, err)
		}
		for id := range album.updates {
			poll.completed[id] = struct{}{}
		}
		delete(poll.albums, group)
	}
	return nil
}

func (poll *poller) run(ctx context.Context) error {
	delay := time.Second
	for ctx.Err() == nil {
		err := poll.pollOnce(ctx, time.Now())
		if err == nil {
			delay = time.Second
			if len(poll.albums) != 0 {
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(250 * time.Millisecond):
				}
			}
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
	target, saved, err := noteTarget(dir, message)
	if err != nil || saved {
		return err
	}
	return writeNoteAtomically(dir, target, content, nil)
}

func noteTarget(dir string, message *models.Message) (string, bool, error) {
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
		return target, true, nil
	case err == nil:
		return "", false, fmt.Errorf("note %q exists and is not a regular file", name)
	case !errors.Is(err, os.ErrNotExist):
		return "", false, err
	}

	// Each output folder belongs to one Telegram group. Ignore the title
	// when looking for its existing note, since the group can be renamed.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false, err
	}
	for _, entry := range entries {
		candidate, hasPrefix := strings.CutPrefix(entry.Name(), prefix)
		label, hasSuffix := strings.CutSuffix(candidate, suffix)
		if !hasPrefix || !hasSuffix || label == "" || !entry.Type().IsRegular() {
			continue
		}
		if label == chatID || !isLegacyChatID(label) {
			return filepath.Join(dir, entry.Name()), true, nil
		}
	}
	return target, false, nil
}

func writeNoteAtomically(dir, target, content string, verify func() error) error {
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
	if verify != nil {
		if err := verify(); err != nil {
			return err
		}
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
