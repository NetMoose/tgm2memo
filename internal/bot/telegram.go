package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-telegram/bot/models"
)

const pollTimeout = 30 * time.Second

type telegramClient struct {
	http     *http.Client
	endpoint string
}

type telegramError struct {
	method     string
	code       int
	retryAfter time.Duration
}

func (err *telegramError) Error() string {
	method := err.method
	if method == "" {
		method = "getUpdates"
	}
	return fmt.Sprintf("Telegram %s returned error %d", method, err.code)
}

func (client telegramClient) getUpdatesWithTimeout(ctx context.Context, offset int64, timeout time.Duration) ([]models.Update, error) {
	params := struct {
		Offset         int64    `json:"offset,omitempty"`
		Timeout        int      `json:"timeout"`
		AllowedUpdates []string `json:"allowed_updates"`
	}{
		Offset:         offset,
		Timeout:        int(timeout / time.Second),
		AllowedUpdates: []string{"message"},
	}
	body, err := json.Marshal(params)
	if err != nil {
		return nil, errors.New("cannot encode Telegram getUpdates request")
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("cannot create Telegram getUpdates request")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// net/http errors can contain the endpoint and its token.
		return nil, errors.New("Telegram getUpdates network error")
	}
	defer response.Body.Close()

	var payload struct {
		OK         bool            `json:"ok"`
		Result     []models.Update `json:"result"`
		ErrorCode  int             `json:"error_code"`
		Parameters struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	decodeErr := json.NewDecoder(response.Body).Decode(&payload)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if response.StatusCode != http.StatusOK || payload.ErrorCode != 0 {
		code := payload.ErrorCode
		if code == 0 {
			code = response.StatusCode
		}
		var retryAfter time.Duration
		seconds := payload.Parameters.RetryAfter
		if seconds > 0 && seconds <= int64((1<<63-1)/time.Second) {
			retryAfter = time.Duration(seconds) * time.Second
		}
		return nil, &telegramError{code: code, retryAfter: retryAfter}
	}
	if decodeErr != nil || !payload.OK || payload.Result == nil {
		return nil, errors.New("invalid Telegram getUpdates response")
	}
	return payload.Result, nil
}
