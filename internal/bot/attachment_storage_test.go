package bot

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NetMoose/tgm2memo/internal/obsidian"
)

func TestSaveAttachmentReusesContentAndRefreshesFilePath(t *testing.T) {
	dir := t.TempDir()
	data := "same document contents"
	var lookupCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botprivate-test-token/getFile":
			lookup := lookupCount.Add(1)
			var request struct {
				ID string `json:"file_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || (request.ID != "doc" && request.ID != "different") {
				t.Errorf("getFile request: %+v, %v", request, err)
			}
			filePath := "documents/valid"
			if lookup == 1 {
				filePath = "documents/expired"
			}
			if request.ID == "different" {
				filePath = "documents/different"
			}
			fmt.Fprintf(w, `{"ok":true,"result":{"file_path":%q,"file_size":%d}}`, filePath, len(data))
		case "/file/botprivate-test-token/documents/expired":
			w.WriteHeader(http.StatusNotFound)
		case "/file/botprivate-test-token/documents/valid":
			io.WriteString(w, data)
		case "/file/botprivate-test-token/documents/different":
			io.WriteString(w, strings.ToUpper(data))
		default:
			t.Errorf("unexpected Telegram request: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := attachmentTestClient(server)
	attachment := obsidian.Attachment{Kind: "document", Name: "../../first.TXT", Candidates: []obsidian.FileCandidate{{ID: "doc"}}}
	result, err := client.saveAttachment(context.Background(), dir, attachment)
	want := fmt.Sprintf("%x.txt", sha256.Sum256([]byte(data)))
	if err != nil || result.Filename != want || result.Reason != "" {
		t.Fatalf("attachment: %+v, %v; want %q", result, err, want)
	}
	attachment.Name = "../../second.csv"
	repeated, err := client.saveAttachment(context.Background(), dir, attachment)
	if lookups := lookupCount.Load(); err != nil || repeated.Filename != want || lookups != 3 {
		t.Fatalf("repeated attachment: %+v, %v, %d lookups; want the same file", repeated, err, lookups)
	}
	checkAttachmentFile(t, dir, want, data)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("resource directory should contain one complete file: %v, %v", files, err)
	}

	attachment.Name = "../../first.TXT"
	attachment.Candidates[0].ID = "different"
	different, err := client.saveAttachment(context.Background(), dir, attachment)
	wantDifferent := fmt.Sprintf("%x.txt", sha256.Sum256([]byte(strings.ToUpper(data))))
	if err != nil || different.Filename != wantDifferent {
		t.Fatalf("document with same name and different content: %+v, %v; want %q", different, err, wantDifferent)
	}
	checkAttachmentFile(t, dir, wantDifferent, strings.ToUpper(data))
}

func TestSaveAttachmentSkipsOversizedAndFallsBackForPhoto(t *testing.T) {
	dir := t.TempDir()
	data := "\xff\xd8\xffimage"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botprivate-test-token/getFile":
			var request struct {
				ID string `json:"file_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.ID != "small" {
				t.Errorf("getFile request: %+v, %v", request, err)
			}
			fmt.Fprintf(w, `{"ok":true,"result":{"file_path":"photos/small.jpg","file_size":%d}}`, len(data))
		case "/file/botprivate-test-token/photos/small.jpg":
			io.WriteString(w, data)
		default:
			t.Errorf("unexpected Telegram request: %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := attachmentTestClient(server)
	large := obsidian.FileCandidate{ID: "large", Size: 21 * 1024 * 1024}
	result, err := client.saveAttachment(context.Background(), dir, obsidian.Attachment{Kind: "document", Candidates: []obsidian.FileCandidate{large}})
	if err != nil || result.Filename != "" || !strings.Contains(result.Reason, "20") {
		t.Fatalf("oversized attachment: %+v, %v", result, err)
	}
	result, err = client.saveAttachment(context.Background(), dir,
		obsidian.Attachment{Kind: "photo", Candidates: []obsidian.FileCandidate{large, {ID: "small"}}})
	want := fmt.Sprintf("%x.jpg", sha256.Sum256([]byte(data)))
	if err != nil || result.Filename != want || result.Reason != "" {
		t.Fatalf("photo fallback: %+v, %v; want %q", result, err, want)
	}
	checkAttachmentFile(t, dir, want, data)
}

func TestSaveAttachmentCleansUpFailuresAndRedactsTelegramErrors(t *testing.T) {
	cases := []struct {
		name       string
		getFile    string
		status     int
		fileStatus int
		retry      time.Duration
		permanent  bool
	}{
		{"truncated transfer", `{"ok":true,"result":{"file_path":"documents/short","file_size":70}}`, 200, 200, 0, false},
		{"invalid download path", `{"ok":true,"result":{"file_path":"documents/../private-test-token"}}`, 200, 0, 0, false},
		{"getFile rate limit", `{"ok":false,"error_code":429,"description":"private-test-token","parameters":{"retry_after":2}}`, 429, 0, 2 * time.Second, false},
		{"download rate limit", `{"ok":true,"result":{"file_path":"documents/rate-limited"}}`, 200, 429, 3 * time.Second, false},
		{"permanent oversized", `{"ok":false,"error_code":400,"description":"Bad Request: file is too big"}`, 400, 0, 0, true},
		{"permanent unavailable", `{"ok":false,"error_code":400,"description":"Bad Request: wrong file identifier/HTTP URL specified"}`, 400, 0, 0, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/botprivate-test-token/getFile" {
					w.WriteHeader(test.status)
					io.WriteString(w, test.getFile)
					return
				}
				if test.fileStatus == 0 || !strings.HasPrefix(r.URL.Path, "/file/botprivate-test-token/documents/") {
					t.Errorf("unexpected download: %s", r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Retry-After", "3")
				w.WriteHeader(test.fileStatus)
				io.WriteString(w, "private-test-token")
			}))
			defer server.Close()
			result, err := attachmentTestClient(server).saveAttachment(context.Background(), dir,
				obsidian.Attachment{Kind: "document", Candidates: []obsidian.FileCandidate{{ID: "doc"}}})
			if result.Filename != "" {
				t.Errorf("invalid file published: %+v", result)
			}
			if test.permanent {
				if err != nil || result.Reason == "" {
					t.Errorf("permanent failure: %+v, %v", result, err)
				}
			} else if err == nil || result.Reason != "" || strings.Contains(err.Error(), "private-test-token") {
				t.Errorf("expected a safe, retryable error, got %+v, %v", result, err)
			}
			var apiError *telegramError
			if test.retry != 0 && (!errors.As(err, &apiError) || apiError.retryAfter != test.retry) {
				t.Errorf("expected retry_after %s, got %v", test.retry, err)
			}
			if files, readErr := os.ReadDir(dir); readErr != nil || len(files) != 0 {
				t.Errorf("directory should remain empty: %v, %v", files, readErr)
			}
		})
	}
}

func TestSaveAttachmentCancelsActiveTransfer(t *testing.T) {
	dir := t.TempDir()
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/botprivate-test-token/getFile" {
			io.WriteString(w, `{"ok":true,"result":{"file_path":"documents/stuck"}}`)
			return
		}
		io.WriteString(w, "partial")
		w.(http.Flusher).Flush()
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := attachmentTestClient(server).saveAttachment(ctx, dir,
			obsidian.Attachment{Kind: "document", Candidates: []obsidian.FileCandidate{{ID: "doc"}}})
		finished <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("download did not start")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("want cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("download did not exit after cancellation")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Errorf("cancelled download left files: %v, %v", files, err)
	}
}

func attachmentTestClient(server *httptest.Server) telegramClient {
	return telegramClient{http: server.Client(), endpoint: server.URL + "/botprivate-test-token/getUpdates"}
}

func checkAttachmentFile(t *testing.T, dir, filename, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, filename))
	if err != nil || string(got) != want {
		t.Errorf("resource file: contents %q, error %v; want %q", got, err, want)
	}
}
