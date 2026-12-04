package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGetUpdatesDecodesTelegramModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var params struct {
			Offset  int64    `json:"offset"`
			Timeout int      `json:"timeout"`
			Allowed []string `json:"allowed_updates"`
		}
		if err := json.NewDecoder(request.Body).Decode(&params); err != nil {
			t.Error(err)
		}
		if request.Method != http.MethodPost || params.Offset != 42 || params.Timeout != 30 || len(params.Allowed) != 1 || params.Allowed[0] != "message" {
			t.Errorf("unexpected Telegram request: %s %+v", request.Method, params)
		}
		fmt.Fprint(writer, `{"ok":true,"result":[
			{"update_id":42,"message":{"message_id":1,"date":1796342400,"chat":{"id":-1001,"type":"supergroup"},"text":"Привет"}},
			{"update_id":43,"message":{"message_id":2,"date":1796342400,"chat":{"id":-1001,"type":"supergroup"},"rich_message":{"blocks":[{"type":"paragraph","text":"Статья"}]}}}
		]}`)
	}))
	defer server.Close()

	client := telegramClient{http: server.Client(), endpoint: server.URL}
	updates, err := client.getUpdatesWithTimeout(context.Background(), 42, pollTimeout)
	if err != nil || len(updates) != 2 {
		t.Fatalf("getUpdates returned %d updates, error %v", len(updates), err)
	}
	if updates[0].ID != 42 || updates[0].Message.Text != "Привет" ||
		updates[1].Message.RichMessage == nil || len(updates[1].Message.RichMessage.Blocks) != 1 {
		t.Fatalf("models did not preserve text and rich_message: %+v", updates)
	}
}

func TestGetUpdatesErrorsAndCancellation(t *testing.T) {
	const fakeToken = "private-test-token"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(writer, `{"ok":false,"error_code":429,"description":"private-test-token","parameters":{"retry_after":2}}`)
	}))
	client := telegramClient{http: server.Client(), endpoint: server.URL + "/" + fakeToken}
	_, err := client.getUpdatesWithTimeout(context.Background(), 0, pollTimeout)
	var apiError *telegramError
	if !errors.As(err, &apiError) || apiError.retryAfter != 2*time.Second || strings.Contains(err.Error(), fakeToken) {
		t.Fatalf("expected sanitized rate limit and retry_after, got %v", err)
	}
	server.Close()

	_, err = client.getUpdatesWithTimeout(context.Background(), 0, pollTimeout)
	if err == nil || strings.Contains(err.Error(), fakeToken) {
		t.Fatalf("expected sanitized network error, got %v", err)
	}
}

func TestGetUpdatesCancelsInFlightRequest(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if _, err := io.Copy(io.Discard, request.Body); err != nil {
			t.Error(err)
		}
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		close(started)
		select {
		case <-request.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	client := telegramClient{http: server.Client(), endpoint: server.URL}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := client.getUpdatesWithTimeout(ctx, 0, pollTimeout)
		finished <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not start")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context cancellation, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled request did not return")
	}
}
