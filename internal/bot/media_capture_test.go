package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPollPublishesUsableResourceBeforeConfirming(t *testing.T) {
	notes, resources := t.TempDir(), t.TempDir()
	const photoNote = "2026-12-04_NetMoose Memo_10.md"
	const largeNote = "2026-12-04_NetMoose Memo_11.md"
	const textNote = "2026-12-04_NetMoose Memo_12.md"
	var offsets []int64
	getFileCalls := 0
	const fixture = `{"ok":true,"result":[
		{"update_id":100,"message":{"message_id":10,"date":1796342400,"chat":{"id":-1,"type":"group","title":"NetMoose Memo"},"photo":[{"file_id":"photo","width":1,"height":1}]}},
		{"update_id":101,"message":{"message_id":11,"date":1796342400,"chat":{"id":-1,"type":"group","title":"NetMoose Memo"},"caption":"Слишком большой","document":{"file_id":"large","file_name":"архив.zip","file_size":99999999}}},
		{"update_id":102,"message":{"message_id":12,"date":1796342400,"chat":{"id":-1,"type":"group","title":"NetMoose Memo"},"text":"Следующее сообщение"}},
		{"update_id":103,"message":{"message_id":13,"date":1796342400,"chat":{"id":-2,"type":"group","title":"Чужой чат"},"photo":[{"file_id":"foreign","width":1,"height":1}]}}
	]}`
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/bot123:dummy/getUpdates":
			var params struct {
				Offset int64 `json:"offset"`
			}
			if err := json.NewDecoder(request.Body).Decode(&params); err != nil {
				t.Error(err)
				writer.WriteHeader(http.StatusBadRequest)
				return
			}
			offsets = append(offsets, params.Offset)
			if params.Offset != 104 {
				fmt.Fprint(writer, fixture)
				return
			}
			entries, err := os.ReadDir(resources)
			if err != nil || len(entries) != 1 {
				t.Errorf("expected a single complete resource, got %v, %v", entries, err)
			} else {
				expectNoteText(t, filepath.Join(notes, photoNote), "]("+entries[0].Name()+")")
			}
			expectNoteText(t, filepath.Join(notes, largeNote), "Слишком большой", "20")
			expectNoteText(t, filepath.Join(notes, textNote), "Следующее сообщение")
			fmt.Fprint(writer, `{"ok":true,"result":[]}`)
		case "/bot123:dummy/getFile":
			getFileCalls++
			var params struct {
				ID string `json:"file_id"`
			}
			if err := json.NewDecoder(request.Body).Decode(&params); err != nil || params.ID != "photo" {
				t.Errorf("only the chosen photo should use getFile, %q, %v", params.ID, err)
			}
			fmt.Fprint(writer, `{"ok":true,"result":{"file_path":"photos/photo.jpg"}}`)
		case "/file/bot123:dummy/photos/photo.jpg":
			if getFileCalls == 1 {
				writer.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			writer.Header().Set("Content-Type", "image/jpeg")
			writer.Write([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0xff, 0xd9})
		default:
			t.Errorf("unexpected Telegram request: %s", request.URL.Path)
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	capture := noteCapture{
		client:   telegramClient{http: server.Client(), endpoint: server.URL + "/bot123:dummy/getUpdates"},
		notesDir: notes, resourcesDir: resources,
	}
	poll := poller{client: capture.client, chatID: -1, save: capture.save}
	now := time.Now()
	if err := poll.pollOnce(context.Background(), now); err == nil {
		t.Fatal("temporary download failure should leave the update pending")
	}
	entries, err := os.ReadDir(notes)
	if err != nil || len(entries) != 0 {
		t.Fatalf("download failure must not publish a note, got %v, %v", entries, err)
	}
	for range 2 {
		if err := poll.pollOnce(context.Background(), now); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(offsets, []int64{0, 0, 104}) {
		t.Errorf("unexpected confirmation sequence: %v", offsets)
	}
}

func expectNoteText(t *testing.T, path string, needles ...string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Error(err)
		return
	}
	for _, needle := range needles {
		if !strings.Contains(string(content), needle) {
			t.Errorf("%s does not contain %q", path, needle)
		}
	}
}
