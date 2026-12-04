package bot

import (
	"context"
	"fmt"

	"github.com/NetMoose/tgm2memo/internal/obsidian"
	"github.com/go-telegram/bot/models"
)

type noteCapture struct {
	client       telegramClient
	notesDir     string
	resourcesDir string
}

func (capture noteCapture) save(ctx context.Context, message *models.Message) error {
	attachments := obsidian.Attachments(message)
	if len(attachments) == 0 {
		body := obsidian.RenderNote(message)
		if body == "" {
			return nil
		}
		return saveNote(capture.notesDir, message, body)
	}

	target, saved, err := noteTarget(capture.notesDir, message)
	if err != nil || saved {
		return err
	}
	resources := make(map[string]obsidian.Resource, len(attachments))
	for _, attachment := range attachments {
		id := attachment.Candidates[0].ID
		if _, loaded := resources[id]; loaded {
			continue
		}
		resource, err := capture.client.saveAttachment(ctx, capture.resourcesDir, attachment)
		if err != nil {
			return fmt.Errorf("save attachment: %w", err)
		}
		resources[id] = resource
	}
	body := obsidian.RenderNoteWithAttachments(message, resources)
	if body == "" {
		return nil
	}
	return writeNoteAtomically(capture.notesDir, target, body, nil)
}

func (capture noteCapture) saveAlbum(ctx context.Context, messages []*models.Message) error {
	saved, err := existingAlbumParts(capture.notesDir, messages[0])
	if err != nil {
		return err
	}
	items := make([]albumNoteItem, 0, len(messages))
	for _, message := range messages {
		if _, exists := saved[message.ID]; exists {
			continue
		}
		attachment := obsidian.Attachment{Kind: obsidian.KindPhoto}
		resource := obsidian.Resource{Reason: "Telegram не передал файл фото"}
		if attachments := obsidian.Attachments(message); len(attachments) != 0 {
			attachment = attachments[0]
			resource, err = capture.client.saveAttachment(ctx, capture.resourcesDir, attachment)
			if err != nil {
				return fmt.Errorf("save album photo %d: %w", message.ID, err)
			}
		}
		items = append(items, albumNoteItem{Message: message, AttachmentMarkdown: obsidian.RenderAttachment(attachment, resource)})
	}
	if len(items) == 0 {
		return nil
	}
	return saveAlbumNote(capture.notesDir, items)
}
