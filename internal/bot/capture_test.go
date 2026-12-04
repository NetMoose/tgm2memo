package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"
)

func TestSaveNoteUsesDestinationDateAndKeepsExistingNote(t *testing.T) {
	dir := t.TempDir()
	message := &models.Message{
		ID: 17, Date: 1796342400,
		Chat: models.Chat{ID: -1001, Type: models.ChatTypeSupergroup, Title: "NetMoose Memo"},
		ForwardOrigin: &models.MessageOrigin{
			Type: models.MessageOriginTypeHiddenUser,
			MessageOriginHiddenUser: &models.MessageOriginHiddenUser{
				Date: 1796256000, SenderUserName: "Original sender",
			},
		},
	}
	if err := saveNote(dir, message, "первое содержимое"); err != nil {
		t.Fatal(err)
	}
	message.Chat.Title = "Новое название"
	if err := saveNote(dir, message, "изменённое содержимое"); err != nil {
		t.Fatal(err)
	}
	message.ID = 18
	if err := saveNote(dir, message, "второе сообщение"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, "2026-12-04_NetMoose Memo_17.md", "первое содержимое")
	assertFile(t, dir, "2026-12-04_Новое название_18.md", "второе сообщение")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("want two complete files, got %v, %v", files, err)
	}
}

func TestSaveNoteRecognizesNamesFromBeforeUpgrade(t *testing.T) {
	dir := t.TempDir()
	const old = "2026-12-04_-1001_17.md"
	if err := os.WriteFile(filepath.Join(dir, old), []byte("сохранённый текст"), 0o600); err != nil {
		t.Fatal(err)
	}
	const other = "2026-12-04_-1009_18.md"
	if err := os.WriteFile(filepath.Join(dir, other), []byte("другая группа"), 0o600); err != nil {
		t.Fatal(err)
	}
	message := &models.Message{ID: 17, Date: 1796342400, Chat: models.Chat{ID: -1001, Title: "NetMoose Memo"}}
	if err := saveNote(dir, message, "повторная доставка"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, old, "сохранённый текст")
	if _, err := os.Stat(filepath.Join(dir, "2026-12-04_NetMoose Memo_17.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replayed message created a second note: %v", err)
	}
	message.ID = 18
	if err := saveNote(dir, message, "своё сообщение"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, "2026-12-04_NetMoose Memo_18.md", "своё сообщение")
	assertFile(t, dir, other, "другая группа")
}

func TestSaveNoteUsesSafeTitle(t *testing.T) {
	dir := t.TempDir()
	message := &models.Message{ID: 17, Date: 1796342400, Chat: models.Chat{ID: -1001, Title: "  Архив/2026: ? . "}}
	if err := saveNote(dir, message, "заметка"); err != nil {
		t.Fatal(err)
	}
	assertFile(t, dir, "2026-12-04_Архив_2026_17.md", "заметка")
	message.ID = 18
	message.Chat.Title = "✨" + strings.Repeat("я", 200)
	if err := saveNote(dir, message, "другая заметка"); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("want two notes, got %v, %v", files, err)
	}
	for _, file := range files {
		if !utf8.ValidString(file.Name()) || len(file.Name()) > 255 {
			t.Errorf("invalid file name %q", file.Name())
		}
	}
}

func TestSaveNoteRejectsDirectoryInPlaceOfFile(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "2026-12-04_-1001_17.md")
	if err := os.Mkdir(name, 0o700); err != nil {
		t.Fatal(err)
	}
	message := &models.Message{ID: 17, Date: 1796342400, Chat: models.Chat{ID: -1001}}
	if err := saveNote(dir, message, "текст"); err == nil {
		t.Fatal("a directory was accepted as an already saved note")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || !files[0].IsDir() {
		t.Fatalf("failed write left extra files: %v, %v", files, err)
	}
}

func TestPollOnceFiltersAndAcknowledgesOnlyPublishedNotes(t *testing.T) {
	dir := t.TempDir()
	const first = "2026-12-04_NetMoose Memo_11.md"
	const second = "2026-12-04_NetMoose Memo_12.md"
	const response = `{"ok":true,"result":[
		{"update_id":108,"message":{"message_id":12,"date":1796342400,"chat":{"id":-1001,"type":"supergroup","title":"NetMoose Memo"},"text":"второе"}},
		{"update_id":101,"message":{"message_id":1,"date":1796342400,"chat":{"id":-1009,"type":"group"},"text":"чужой чат"}},
		{"update_id":102,"edited_message":{"message_id":11,"date":1796342400,"chat":{"id":-1001,"type":"supergroup"},"text":"правка"}},
		{"update_id":106,"message":{"message_id":11,"date":1796342400,"chat":{"id":-1001,"type":"supergroup","title":"NetMoose Memo"},
			"forward_origin":{"type":"hidden_user","date":1796256000,"sender_user_name":"Sender"},"text":"первое"}}
	]}`
	var offsets []int64
	observe := func(offset int64) {
		offsets = append(offsets, offset)
		switch offset {
		case 107:
			assertFile(t, dir, first, "первое")
			if _, err := os.Stat(filepath.Join(dir, second)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("second file should be absent until retry, got %v", err)
			}
		case 109:
			assertFile(t, dir, first, "правка в Obsidian")
			assertFile(t, dir, second, "второе")
		}
	}
	client := testPollClient(t, func(offset int64) string {
		observe(offset)
		switch offset {
		case 107:
			return `{"ok":true,"result":[{"update_id":108,"message":{"message_id":12,"date":1796342400,"chat":{"id":-1001,"type":"supergroup","title":"NetMoose Memo"},"text":"второе"}}]}`
		case 109:
			return `{"ok":true,"result":[]}`
		default:
			return response
		}
	})
	const chatID int64 = -1001
	poll := poller{client: client, chatID: chatID}
	poll.save = func(_ context.Context, message *models.Message) error {
		if message.ID == 12 {
			return saveNote(filepath.Join(dir, "missing"), message, message.Text)
		}
		return saveNote(dir, message, message.Text)
	}
	ctx := context.Background()
	now := time.Now()
	if err := poll.pollOnce(ctx, now); err == nil {
		t.Fatal("missing writable directory should fail the update")
	}

	poll.save = func(_ context.Context, message *models.Message) error { return saveNote(dir, message, message.Text) }
	if err := poll.pollOnce(ctx, now); err != nil {
		t.Fatal(err)
	}
	// Restart before the second successful batch is acknowledged. A user edit
	// to the existing note must survive delivery of that batch again.
	restarted := poller{client: client, chatID: chatID, save: poll.save}
	if err := os.WriteFile(filepath.Join(dir, first), []byte("правка в Obsidian"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := restarted.pollOnce(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(offsets, []int64{0, 107, 0, 109}) {
		t.Errorf("unexpected acknowledgement sequence: %v", offsets)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("wrong chat, edits and retries must leave only two notes, got %v, %v", files, err)
	}
}

func TestPollOnceDropsStaleOffset(t *testing.T) {
	client := testPollClient(t, func(offset int64) string {
		if offset != 0 {
			t.Errorf("after seven days want no offset, got %d", offset)
		}
		return `{"ok":true,"result":[]}`
	})
	now := time.Now()
	poll := poller{client: client, offset: 80, offsetSince: now.Add(-7 * 24 * time.Hour)}
	if err := poll.pollOnce(context.Background(), now); err != nil {
		t.Fatal(err)
	}
}

func TestPollRetriesRateLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	retriedAfter := make(chan time.Duration, 1)
	var firstRequest time.Time
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if firstRequest.IsZero() {
			firstRequest = time.Now()
			writer.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(writer, `{"ok":false,"error_code":429,"parameters":{"retry_after":2}}`)
			return
		}
		retriedAfter <- time.Since(firstRequest)
		cancel()
		fmt.Fprint(writer, `{"ok":true,"result":[]}`)
	}))
	defer server.Close()

	poll := poller{client: telegramClient{http: server.Client(), endpoint: server.URL}}
	if err := poll.run(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case elapsed := <-retriedAfter:
		if elapsed < 2*time.Second {
			t.Errorf("retried after %s, expected at least 2 seconds", elapsed)
		}
	default:
		t.Error("did not retry")
	}
}

func testPollClient(t *testing.T, respond func(int64) string) telegramClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var params struct {
			Offset int64 `json:"offset"`
		}
		if err := json.NewDecoder(request.Body).Decode(&params); err != nil {
			t.Error(err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		fmt.Fprint(writer, respond(params.Offset))
	}))
	t.Cleanup(server.Close)
	return telegramClient{http: server.Client(), endpoint: server.URL}
}

func assertFile(t *testing.T, dir, name, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(got) != want {
		t.Errorf("file %s: got %q, err %v, want %q", name, got, err, want)
	}
}
