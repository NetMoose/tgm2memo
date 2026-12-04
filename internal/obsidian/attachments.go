package obsidian

import (
	"cmp"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/go-telegram/bot/models"
)

const (
	KindPhoto    = "photo"
	KindAudio    = "audio"
	KindVoice    = "voice"
	KindDocument = "document"
)

type Attachment struct {
	Kind       string
	Name       string
	MIMEType   string
	Candidates []FileCandidate
}

type FileCandidate struct {
	ID   string
	Size int64
}

// Resource describes an available local file or a permanent reason for skipping it.
type Resource struct {
	Filename string
	Reason   string
}

// Attachments lists downloadable message and article media, once per primary file ID.
func Attachments(message *models.Message) []Attachment {
	var attachments []Attachment
	seen := map[string]bool{}
	add := func(attachment Attachment) {
		if len(attachment.Candidates) == 0 {
			return
		}
		id := attachment.Candidates[0].ID
		if !seen[id] {
			seen[id] = true
			attachments = append(attachments, attachment)
		}
	}
	add(messageAttachment(message))
	if message.RichMessage != nil {
		walkRichAttachments(message.RichMessage.Blocks, add)
	}
	return attachments
}

func messageAttachment(message *models.Message) Attachment {
	switch {
	case len(message.Photo) != 0:
		return photoAttachment(message.Photo)
	case message.Audio != nil:
		audio := message.Audio
		return fileAttachment(KindAudio, audio.FileName, audio.MimeType, audio.FileID, audio.FileSize)
	case message.Voice != nil:
		voice := message.Voice
		return fileAttachment(KindVoice, "", voice.MimeType, voice.FileID, voice.FileSize)
	case message.Document != nil && message.Animation == nil:
		document := message.Document
		return fileAttachment(KindDocument, document.FileName, document.MimeType, document.FileID, document.FileSize)
	default:
		return Attachment{}
	}
}

func walkRichAttachments(blocks []models.RichBlock, add func(Attachment)) {
	for _, block := range blocks {
		switch {
		case block.RichBlockList != nil:
			for _, item := range block.RichBlockList.Items {
				walkRichAttachments(item.Blocks, add)
			}
		case block.RichBlockBlockQuotation != nil:
			walkRichAttachments(block.RichBlockBlockQuotation.Blocks, add)
		case block.RichBlockDetails != nil:
			walkRichAttachments(block.RichBlockDetails.Blocks, add)
		case block.RichBlockCollage != nil:
			walkRichAttachments(block.RichBlockCollage.Blocks, add)
		case block.RichBlockSlideshow != nil:
			walkRichAttachments(block.RichBlockSlideshow.Blocks, add)
		default:
			attachment, _ := richAttachment(block)
			add(attachment)
		}
	}
}

func richAttachment(block models.RichBlock) (Attachment, *models.RichBlockCaption) {
	switch {
	case block.RichBlockPhoto != nil:
		photo := block.RichBlockPhoto
		return photoAttachment(photo.Photo), photo.Caption
	case block.RichBlockAudio != nil:
		audio := block.RichBlockAudio.Audio
		return fileAttachment(KindAudio, audio.FileName, audio.MimeType, audio.FileID, audio.FileSize), block.RichBlockAudio.Caption
	case block.RichBlockVoiceNote != nil:
		voice := block.RichBlockVoiceNote.VoiceNote
		return fileAttachment(KindVoice, "", voice.MimeType, voice.FileID, voice.FileSize), block.RichBlockVoiceNote.Caption
	case block.RichBlockDocument != nil:
		document := block.RichBlockDocument.Document
		return fileAttachment(KindDocument, document.FileName, document.MimeType, document.FileID, document.FileSize), block.RichBlockDocument.Caption
	default:
		return Attachment{}, nil
	}
}

func photoAttachment(sizes []models.PhotoSize) Attachment {
	ordered := slices.Clone(sizes)
	slices.SortStableFunc(ordered, func(a, b models.PhotoSize) int {
		byArea := cmp.Compare(int64(b.Width)*int64(b.Height), int64(a.Width)*int64(a.Height))
		if byArea != 0 {
			return byArea
		}
		return cmp.Compare(b.FileSize, a.FileSize)
	})
	attachment := Attachment{Kind: KindPhoto}
	seen := make(map[string]bool, len(ordered))
	for _, photo := range ordered {
		if photo.FileID != "" && !seen[photo.FileID] {
			seen[photo.FileID] = true
			attachment.Candidates = append(attachment.Candidates, FileCandidate{ID: photo.FileID, Size: int64(photo.FileSize)})
		}
	}
	return attachment
}

func fileAttachment(kind, name, mimeType, id string, size int64) Attachment {
	attachment := Attachment{Kind: kind, Name: name, MIMEType: mimeType}
	if id != "" {
		attachment.Candidates = []FileCandidate{{ID: id, Size: size}}
	}
	return attachment
}

func (attachment Attachment) label() string {
	label := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, attachment.Name))
	if label != "" {
		return label
	}
	switch attachment.Kind {
	case KindPhoto:
		return "Фото"
	case KindAudio:
		return "Аудио"
	case KindVoice:
		return "Голосовое сообщение"
	default:
		return "Документ"
	}
}

// RenderAttachment renders one resolved resource for use in a note or an album.
func RenderAttachment(attachment Attachment, resource Resource) string {
	label := markdown.literal(attachment.label())
	if resource.Reason != "" {
		return label + " — " + markdown.literal(resource.Reason)
	}
	filename := resource.Filename
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "/\\") {
		return ""
	}
	destination := url.PathEscape(filename)
	if attachment.Kind == KindPhoto {
		return "![Фото](" + destination + ")"
	}
	if attachment.Kind == KindAudio || attachment.Kind == KindVoice {
		switch strings.ToLower(path.Ext(filename)) {
		case ".flac", ".m4a", ".mp3", ".ogg", ".wav", ".webm", ".3gp":
			return "![[_resources/" + destination + "]]"
		}
	}
	return "[" + label + "](_resources/" + destination + ")"
}
