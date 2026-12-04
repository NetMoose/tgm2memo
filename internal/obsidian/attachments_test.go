package obsidian

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestAttachmentsExtractsMediaAndOrdersPhotoCandidates(t *testing.T) {
	fixture := `{
		"photo":[
			{"file_id":"small","width":320,"height":200,"file_size":1024},
			{"file_id":"large","width":1280,"height":800,"file_size":2048},
			{"file_id":"medium","width":800,"height":500},
			{"width":4000,"height":5000}
		],
		"rich_message":{"blocks":[
			{"type":"list","items":[{"blocks":[{"type":"audio",
				"audio":{"file_id":"audio","file_name":"Соната.mp3","mime_type":"audio/mpeg","file_size":42}}]}]},
			{"type":"details","summary":"Дополнения","blocks":[
				{"type":"voice_note","voice_note":{"file_id":"voice","mime_type":"audio/ogg"}},
				{"type":"document","document":{"file_id":"doc","file_name":"Отчёт.pdf"}}
			]}
		]}
	}`
	message := attachmentMessage(t, fixture)
	got := Attachments(message)
	want := []Attachment{
		{Kind: KindPhoto, Candidates: []FileCandidate{{ID: "large", Size: 2048}, {ID: "medium"}, {ID: "small", Size: 1024}}},
		{Kind: KindAudio, Name: "Соната.mp3", MIMEType: "audio/mpeg", Candidates: []FileCandidate{{ID: "audio", Size: 42}}},
		{Kind: KindVoice, MIMEType: "audio/ogg", Candidates: []FileCandidate{{ID: "voice"}}},
		{Kind: KindDocument, Name: "Отчёт.pdf", Candidates: []FileCandidate{{ID: "doc"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Attachments() = %#v, want %#v", got, want)
	}
	if message.Photo[0].FileID != "small" {
		t.Error("extraction reordered the message's original variants")
	}
}

func TestRenderNoteWithAttachments(t *testing.T) {
	tests := []struct {
		name     string
		fixture  string
		resource Resource
		want     []string
	}{
		{"photo without caption",
			`{"date":1796342400,"photo":[{"file_id":"file","width":20,"height":15}]}`,
			Resource{Filename: "image.jpg"},
			[]string{"title: \"Фото\"", "created: 2026-12-04", "\n\n![Фото](image.jpg)"}},
		{"caption above photo",
			`{"caption":"Фото","caption_entities":[{"type":"bold","offset":0,"length":4}],
				"show_caption_above_media":true,"photo":[{"file_id":"file"}]}`,
			Resource{Filename: "image.jpg"},
			[]string{"title: \"Фото\"", "**Фото**\n\n![Фото](image.jpg)"}},
		{"audio",
			`{"audio":{"file_id":"file","file_name":"Соната.mp3"}}`,
			Resource{Filename: "audio.mp3"},
			[]string{"title: \"Соната.mp3\"", "![[_resources/audio.mp3]]"}},
		{"voice",
			`{"voice":{"file_id":"file","mime_type":"audio/ogg"}}`,
			Resource{Filename: "voice.ogg"},
			[]string{"title: \"Голосовое сообщение\"", "![[_resources/voice.ogg]]"}},
		{"unsupported audio extension",
			`{"audio":{"file_id":"file","file_name":"Отрывок.aac"}}`,
			Resource{Filename: "audio.aac"},
			[]string{"[Отрывок.aac](_resources/audio.aac)"}},
		{"document link with escaped original name",
			`{"document":{"file_id":"file","file_name":"Отчёт [финал].pdf"}}`,
			Resource{Filename: "doc.pdf"},
			[]string{"[Отчёт \\[финал\\].pdf](_resources/doc.pdf)"}},
		{"oversized document",
			`{"document":{"file_id":"file","file_name":"Большой.pdf"},"caption":"Сопроводительный текст"}`,
			Resource{Reason: "Превышен лимит Telegram"},
			[]string{"Большой.pdf", "Превышен лимит Telegram", "Сопроводительный текст"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RenderNoteWithAttachments(attachmentMessage(t, tt.fixture), map[string]Resource{"file": tt.resource})
			for _, fragment := range tt.want {
				if !strings.Contains(got, fragment) {
					t.Errorf("missing %q in note:\n%s", fragment, got)
				}
			}
			if tt.resource.Reason != "" && strings.Contains(got, "](") {
				t.Errorf("unavailable resource produced link:\n%s", got)
			}
		})
	}
}

func TestRenderNoteKeepsRichMediaInItsOriginalPosition(t *testing.T) {
	fixture := `{"rich_message":{"blocks":[
		{"type":"paragraph","text":"До фотографии"},
		{"type":"photo","photo":[{"file_id":"photo"}],"caption":{"text":{"type":"bold","text":"Подпись"}}},
		{"type":"paragraph","text":"После фотографии"},
		{"type":"details","summary":"Запись","blocks":[{"type":"voice_note","voice_note":{"file_id":"voice"}}]}
	]}}`
	note := RenderNoteWithAttachments(attachmentMessage(t, fixture), map[string]Resource{
		"photo": {Filename: "image.jpg"},
		"voice": {Filename: "voice.ogg"},
	})
	want := "До фотографии\n\n![Фото](image.jpg)\n\n**Подпись**\n\nПосле фотографии\n\n> [!note]- Запись\n> ![[_resources/voice.ogg]]"
	if !strings.HasSuffix(note, want) {
		t.Errorf("note =\n%s\nwant suffix:\n%s", note, want)
	}
}

func TestRenderAlbumNoteKeepsOriginalMetadata(t *testing.T) {
	message := attachmentMessage(t, `{"message_id":15,"date":1796342400,
		"chat":{"type":"group","title":"NetMoose Memo"},
		"caption":"Снимки","caption_entities":[{"type":"bold","offset":0,"length":6}]}`)
	if got := RenderCaption(message); got != "**Снимки**" {
		t.Errorf("caption = %q", got)
	}
	body := "![Фото](first.jpg)\n\n![Фото](second.jpg)"
	note := RenderAlbumNote(message, "Общий заголовок\nВторая строка", body)
	for _, fragment := range []string{"title: \"Общий заголовок\"", "source: \"NetMoose Memo\"", "created: 2026-12-04", "\n\n" + body} {
		if !strings.Contains(note, fragment) {
			t.Errorf("missing %q in album:\n%s", fragment, note)
		}
	}
}

func attachmentMessage(t *testing.T, fixture string) *models.Message {
	t.Helper()
	var message models.Message
	if err := json.Unmarshal([]byte(fixture), &message); err != nil {
		t.Fatal(err)
	}
	return &message
}
