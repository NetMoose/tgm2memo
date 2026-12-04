package obsidian

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestRenderNoteAddsObsidianProperties(t *testing.T) {
	var message models.Message
	fixture := `{
		"message_id":115,"date":1796342400,
		"chat":{"id":-5299133149,"type":"group","title":"NetMoose Memo"},
		"from":{"id":101,"first_name":"Анна","last_name":"Иванова"},
		"text":"Заметка: \"пример\"\nВторая строка"
	}`
	if err := json.Unmarshal([]byte(fixture), &message); err != nil {
		t.Fatal(err)
	}
	want := `---
title: "Заметка: \"пример\""
source: "NetMoose Memo"
author: "Анна Иванова"
published:
created: 2026-12-04
description:
tags:
  - "telegram"
---

Заметка: "пример"
Вторая строка`
	if got := RenderNote(&message); got != want {
		t.Errorf("RenderNote() =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderNoteSourceLinksToTelegramMessage(t *testing.T) {
	tests := []struct {
		name string
		json string
		want []string
	}{
		{
			name: "original channel post before receiving group",
			json: `{"message_id":115,"date":1796342400,
			"chat":{"id":-1001234567890,"type":"supergroup","title":"NetMoose Memo"},
			"forward_origin":{"type":"channel","date":1796256000,"message_id":42,
				"chat":{"id":-1001234567000,"type":"channel","username":"sourcechannel","title":"Канал"},
				"author_signature":"Автор канала"},
			"rich_message":{"blocks":[{"type":"paragraph","text":"Вступление"},
				{"type":"heading","size":1,"text":"Название статьи"}]}}`,
			want: []string{`title: "Название статьи"`, `source: "https://t.me/sourcechannel/42"`,
				`author: "Автор канала"`, "published: 2026-12-03", "\n\nВступление\n\n# Название статьи"},
		},
		{
			name: "receiving private supergroup when original id is unavailable",
			json: `{"message_id":115,"date":1796342400,
			"chat":{"id":-1001234567890,"type":"supergroup","title":"NetMoose Memo"},
			"forward_origin":{"type":"hidden_user","date":1796256000,"sender_user_name":"Автор"},
			"text":"Пересланный текст"}`,
			want: []string{`source: "https://t.me/c/1234567890/115"`, `author: "Автор"`},
		},
		{
			name: "original chat name if neither link is available",
			json: `{"message_id":115,"date":1796342400,
			"chat":{"id":-5299133149,"type":"group","title":"NetMoose Memo"},
			"forward_origin":{"type":"chat","date":1796256000,"sender_chat":{"id":-5,"type":"group","title":"Исходная группа"}},
			"text":"Заметка"}`,
			want: []string{`source: "Исходная группа"`, "\nauthor:\n"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var message models.Message
			if err := json.Unmarshal([]byte(test.json), &message); err != nil {
				t.Fatal(err)
			}
			note := RenderNote(&message)
			for _, expected := range test.want {
				if !strings.Contains(note, expected) {
					t.Errorf("missing %q in note:\n%s", expected, note)
				}
			}
		})
	}
}

func TestRenderNoteSkipsMediaWithoutText(t *testing.T) {
	message := models.Message{ID: 115, Date: 1796342400, Photo: []models.PhotoSize{{FileID: "example"}}}
	if got := RenderNote(&message); got != "" {
		t.Errorf("media without text produced a note: %q", got)
	}
}
