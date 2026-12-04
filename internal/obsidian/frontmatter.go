package obsidian

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"
)

func frontmatter(message *models.Message, title string) string {
	origin := messageOrigin(message)
	source := telegramMessageLink(origin.chat, origin.messageID)
	if source == "" {
		source = telegramMessageLink(message.Chat, message.ID)
	}
	if source == "" {
		source = strings.TrimSpace(origin.chat.Title)
	}
	if source == "" {
		source = strings.TrimSpace(message.Chat.Title)
	}

	return fmt.Sprintf(
		"---\ntitle:%s\nsource:%s\nauthor:%s\npublished:%s\ncreated:%s\ndescription:\ntags:\n  - \"telegram\"\n---\n\n",
		yamlText(title), yamlText(source), yamlText(origin.author),
		yamlDate(origin.date), yamlDate(message.Date),
	)
}

func noteTitle(message *models.Message) string {
	if message.RichMessage != nil {
		var paragraph string
		for _, block := range message.RichMessage.Blocks {
			if heading := block.RichBlockSectionHeading; heading != nil {
				if title := firstTextLine(plainText.richText(heading.Text)); title != "" {
					return title
				}
			}
			if block.RichBlockParagraph != nil && paragraph == "" {
				paragraph = firstTextLine(plainText.richText(block.RichBlockParagraph.Text))
			}
		}
		if paragraph != "" {
			return paragraph
		}
	}
	if title := firstTextLine(message.Text); title != "" {
		return title
	}
	return firstTextLine(message.Caption)
}

func firstTextLine(value string) string {
	for line := range strings.SplitSeq(value, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

type noteOrigin struct {
	author    string
	date      int
	chat      models.Chat
	messageID int
}

func messageOrigin(message *models.Message) noteOrigin {
	origin := message.ForwardOrigin
	if origin == nil {
		if message.AuthorSignature != "" {
			return noteOrigin{author: message.AuthorSignature}
		}
		if message.SenderChat != nil {
			return noteOrigin{author: message.SenderChat.Title}
		}
		if message.From != nil {
			return noteOrigin{author: userName(*message.From)}
		}
		return noteOrigin{}
	}

	switch {
	case origin.MessageOriginChannel != nil:
		channel := origin.MessageOriginChannel
		return noteOrigin{author: signature(channel.AuthorSignature), date: channel.Date, chat: channel.Chat, messageID: channel.MessageID}
	case origin.MessageOriginChat != nil:
		chat := origin.MessageOriginChat
		return noteOrigin{author: signature(chat.AuthorSignature), date: chat.Date, chat: chat.SenderChat}
	case origin.MessageOriginUser != nil:
		user := origin.MessageOriginUser
		return noteOrigin{author: userName(user.SenderUser), date: user.Date}
	case origin.MessageOriginHiddenUser != nil:
		user := origin.MessageOriginHiddenUser
		return noteOrigin{author: user.SenderUserName, date: user.Date}
	default:
		return noteOrigin{}
	}
}

func userName(user models.User) string {
	return strings.TrimSpace(user.FirstName + " " + user.LastName)
}

func signature(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func telegramMessageLink(chat models.Chat, messageID int) string {
	if messageID <= 0 || (chat.Type != models.ChatTypeChannel && chat.Type != models.ChatTypeSupergroup) {
		return ""
	}
	if chat.Username != "" {
		return fmt.Sprintf("https://t.me/%s/%d", chat.Username, messageID)
	}

	// Private links use the MTProto channel ID, not the Bot API dialog ID.
	const botAPIChannelOffset int64 = 1_000_000_000_000
	const maxChannelID int64 = 997_852_516_352
	if chat.ID >= -botAPIChannelOffset || chat.ID < -(botAPIChannelOffset+maxChannelID) {
		return ""
	}
	return fmt.Sprintf("https://t.me/c/%d/%d", -chat.ID-botAPIChannelOffset, messageID)
}

func yamlText(value string) string {
	if value == "" {
		return ""
	}
	// A JSON-quoted string is a YAML 1.2 double-quoted scalar.
	quoted, _ := json.Marshal(value)
	return " " + string(quoted)
}

func yamlDate(timestamp int) string {
	if timestamp <= 0 {
		return ""
	}
	return " " + time.Unix(int64(timestamp), 0).UTC().Format(time.DateOnly)
}
