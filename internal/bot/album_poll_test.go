package bot

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

func TestPollCollectsInterleavedAlbumsBeforeConfirming(t *testing.T) {
	first := []models.Update{
		{ID: 100, Message: &models.Message{ID: 10, Chat: models.Chat{ID: -1, Type: models.ChatTypeGroup}, Text: "before"}},
		albumUpdate(101, 12, "first"),
		albumUpdate(102, 14, "second"),
		{ID: 103, Message: &models.Message{ID: 16, Chat: models.Chat{ID: -1, Type: models.ChatTypeGroup}, Text: "between"}},
	}
	later := append(slices.Clone(first), albumUpdate(104, 11, "first"), albumUpdate(105, 15, "second"))
	var requested []int64
	client := testPollClient(t, func(offset int64) string {
		requested = append(requested, offset)
		updates := first
		if len(requested) > 1 {
			updates = later
		}
		return pendingResponse(t, updates, offset)
	})
	var savedMessages []int
	var savedAlbums [][]int
	poll := poller{
		client: client,
		chatID: -1,
		save: func(_ context.Context, message *models.Message) error {
			savedMessages = append(savedMessages, message.ID)
			return nil
		},
		saveAlbum: func(_ context.Context, messages []*models.Message) error {
			var ids []int
			for _, message := range messages {
				ids = append(ids, message.ID)
			}
			savedAlbums = append(savedAlbums, ids)
			return nil
		},
	}
	now := time.Now()
	for _, step := range []time.Duration{0, time.Second, 3 * time.Second} {
		if err := poll.pollOnce(context.Background(), now.Add(step)); err != nil {
			t.Fatal(err)
		}
	}
	if len(savedAlbums) != 0 {
		t.Fatalf("albums were saved before the quiet period: %v", savedAlbums)
	}
	for _, step := range []time.Duration{4500 * time.Millisecond, 5 * time.Second} {
		if err := poll.pollOnce(context.Background(), now.Add(step)); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(requested, []int64{0, 101, 101, 101, 106}) {
		t.Errorf("offset must stay at the first unpublished album part, got %v", requested)
	}
	if !slices.Equal(savedMessages, []int{10, 16}) {
		t.Errorf("ordinary messages should be handled once while albums are pending, got %v", savedMessages)
	}
	if len(savedAlbums) != 2 || !slices.Equal(savedAlbums[0], []int{11, 12}) || !slices.Equal(savedAlbums[1], []int{14, 15}) {
		t.Errorf("want two ordered albums, got %v", savedAlbums)
	}
}

func TestPollRestartReassemblesUnconfirmedAlbum(t *testing.T) {
	items := []models.Update{albumUpdate(201, 30, "album"), albumUpdate(202, 31, "album")}
	var requested []int64
	client := testPollClient(t, func(offset int64) string {
		requested = append(requested, offset)
		return pendingResponse(t, items, offset)
	})
	var saved int
	saveAlbum := func(_ context.Context, messages []*models.Message) error {
		saved++
		if len(messages) != 2 {
			t.Errorf("restarted poller lost an album part: %v", messages)
		}
		return nil
	}
	now := time.Now()
	first := poller{client: client, chatID: -1, saveAlbum: saveAlbum}
	if err := first.pollOnce(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	second := poller{client: client, chatID: -1, saveAlbum: saveAlbum}
	for _, step := range []time.Duration{time.Second, 5 * time.Second, 6 * time.Second} {
		if err := second.pollOnce(context.Background(), now.Add(step)); err != nil {
			t.Fatal(err)
		}
	}
	if saved != 1 || !slices.Equal(requested, []int64{0, 0, 0, 203}) {
		t.Errorf("saved %d album(s), requested offsets %v", saved, requested)
	}
}

func albumUpdate(updateID int64, messageID int, group string) models.Update {
	return models.Update{ID: updateID, Message: &models.Message{
		ID: messageID, Chat: models.Chat{ID: -1, Type: models.ChatTypeGroup},
		MediaGroupID: group, Photo: []models.PhotoSize{{FileID: "photo"}},
	}}
}

func pendingResponse(t *testing.T, updates []models.Update, offset int64) string {
	t.Helper()
	pending := []models.Update{}
	for _, update := range updates {
		if update.ID >= offset {
			pending = append(pending, update)
		}
	}
	data, err := json.Marshal(pending)
	if err != nil {
		t.Error(err)
	}
	return `{"ok":true,"result":` + string(data) + "}"
}
