package obsidian

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestRenderNoteText(t *testing.T) {
	tests := []struct {
		name string
		json string
		want string
	}{
		{
			name: "UTF-16 with nested spans and literal notation",
			json: `{"text":"😀 Привет\n[текст]", "entities":[{"type":"italic","offset":4,"length":2},{"type":"bold","offset":3,"length":6}]}`,
			want: "😀 **П*ри*вет**\n\\[текст\\]",
		},
		{
			name: "quote, link, and literal backticks in a code block",
			json: `{"text":"Раз\nДва\nсайт\n` + "\u0060\u0060\u0060" + `\nx < y","entities":[{"type":"blockquote","offset":0,"length":7},{"type":"text_link","offset":8,"length":4,"url":"https://example.com/a_(b)"},{"type":"pre","offset":13,"length":9,"language":"go"}]}`,
			want: "> Раз\n> Два\n\n[сайт](<https://example.com/a_(b)>)\n\n" + strings.Repeat("\u0060", 4) + "go\n" + strings.Repeat("\u0060", 3) + "\nx < y\n" + strings.Repeat("\u0060", 4),
		},
		{
			name: "caption and literal HTML",
			json: `{"caption":"Фото <b>","caption_entities":[{"type":"underline","offset":0,"length":4}]}`,
			want: "<u>Фото</u> \\<b\\>",
		},
		{
			name: "external article link",
			json: `{"text":"Читать","link_preview_options":{"url":"https://example.com/article"}}`,
			want: "Читать\n\n<https://example.com/article>",
		},
		{
			name: "media without text",
			json: `{"photo":[{"file_id":"example"}]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var message models.Message
			if err := json.Unmarshal([]byte(test.json), &message); err != nil {
				t.Fatal(err)
			}
			if got := RenderNote(&message); got != test.want {
				t.Errorf("RenderNote() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRenderNoteRichArticle(t *testing.T) {
	var message models.Message
	fixture := `{"text":"Plain preview", "rich_message":{"blocks":[
		{"type":"divider"},
		{"type":"heading","size":2,"text":"Раздел"},
		{"type":"paragraph","text":["Открой ",{"type":"url","text":{"type":"bold","text":"сайт"},"url":"https://example.com"}]},
		{"type":"list","items":[{"label":"1.","type":"1","value":1,"blocks":[
			{"type":"paragraph","text":"Родитель"},
			{"type":"list","items":[{"label":"•","blocks":[{"type":"paragraph","text":"Вложенный"}]}]}
		]}]},
		{"type":"blockquote","blocks":[{"type":"paragraph","text":"Цитата"}],"credit":"Источник"},
		{"type":"pre","language":"go","text":"a < b\n"},
		{"type":"photo","photo":[],"caption":{"text":"Подпись","credit":"Фотоархив"}},
		{"type":"map","location":{"latitude":55,"longitude":60},"zoom":9,"width":200,"height":120,"caption":{"text":"Место"}},
		{"type":"table","cells":[[{"text":"Имя","is_header":true,"align":"left"}],[{"text":"Ада"}]]},
		{"type":"table","caption":"Итого","cells":[
			[{"text":{"type":"bold","text":"A & B"},"is_header":true,"colspan":2}],
			[{"text":["первая\nстрока",{"type":"italic","text":" ячейка"}]}, {"text":"<ok>"}]
		]},
		{"type":"details","summary":"Подробности","is_open":true,"blocks":[{"type":"paragraph","text":"Детали"}]},
		{"type":"expandable_blockquote","text":"Скрытая цитата"}
	]}}`
	if err := json.Unmarshal([]byte(fixture), &message); err != nil {
		t.Fatal(err)
	}
	output := RenderNote(&message)
	wantBlocks := []string{
		"***",
		"## Раздел",
		"Открой [**сайт**](<https://example.com>)",
		"1. Родитель\n\n   - Вложенный",
		"> Цитата\n>\n> Источник",
		strings.Repeat("\u0060", 3) + "go\na < b\n" + strings.Repeat("\u0060", 3),
		"Подпись\n\nФотоархив",
		"Место",
		"| Имя |\n| :--- |\n| Ада |",
		"<table>\n<caption>Итого</caption>\n<tr><th colspan=\"2\"><strong>A &amp; B</strong></th></tr>\n<tr><td>первая<br>строка<em> ячейка</em></td><td>&lt;ok&gt;</td></tr>\n</table>",
		"> [!note]+ Подробности\n> Детали",
		"> [!quote]-\n> Скрытая цитата",
	}
	if want := strings.Join(wantBlocks, "\n\n"); output != want {
		t.Errorf("RenderNote() =\n%s\nwant:\n%s", output, want)
	}
}

func TestRenderNoteTablePipesAndHeaders(t *testing.T) {
	var message models.Message
	fixture := "{\"rich_message\":{\"blocks\":[\n" +
		"{\"type\":\"table\",\"cells\":[[{\"text\":\"Обычная\",\"is_header\":true}],[{\"text\":{\"type\":\"code\",\"text\":\"a|b\"}}]]},\n" +
		"{\"type\":\"table\",\"cells\":[[{\"text\":\"Выделено\",\"is_header\":true},{\"text\":\"Обычная ячейка\"}]]}\n" +
		"]}}"
	if err := json.Unmarshal([]byte(fixture), &message); err != nil {
		t.Fatal(err)
	}
	output := RenderNote(&message)
	want := "| Обычная |\n| --- |\n| `a\\|b` |\n\n<table>\n<tr><th>Выделено</th><td>Обычная ячейка</td></tr>\n</table>"
	if output != want {
		t.Errorf("RenderNote() =\n%s\nwant:\n%s", output, want)
	}
}
