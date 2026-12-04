package bot

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/NetMoose/tgm2memo/internal/obsidian"
	"github.com/go-telegram/bot/models"
)

const (
	albumStart = "<!-- tgm2memo:album:start -->"
	albumEnd   = "<!-- tgm2memo:album:end -->"
	albumPart  = "<!-- tgm2memo:album:item "
)

var errAlbumMarkers = errors.New("album note has damaged markers")

type albumNoteItem struct {
	Message            *models.Message
	AttachmentMarkdown string
}

type storedAlbumPart struct {
	id          int
	offset      int
	captionHash string
}

type albumNote struct {
	path       string
	content    string
	lineEnding string
	end        int
	parts      []storedAlbumPart
}

func albumSuffix(message *models.Message) string {
	key := fmt.Sprintf("%d:%s", message.Chat.ID, message.MediaGroupID)
	return fmt.Sprintf("_album-%x.md", sha256.Sum256([]byte(key)))
}

func findAlbumNote(dir string, message *models.Message) (albumNote, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return albumNote{}, err
	}
	suffix := albumSuffix(message)
	var path string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), suffix) {
			continue
		}
		if !entry.Type().IsRegular() {
			return albumNote{}, fmt.Errorf("album note %q is not a regular file", entry.Name())
		}
		if path != "" {
			return albumNote{}, errors.New("multiple notes found for the same album")
		}
		path = filepath.Join(dir, entry.Name())
	}
	if path == "" {
		return albumNote{}, nil
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return albumNote{}, err
	}
	note, err := parseAlbumNote(string(content))
	if err != nil {
		return albumNote{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	note.path = path
	return note, nil
}

func existingAlbumParts(dir string, message *models.Message) (map[int]struct{}, error) {
	note, err := findAlbumNote(dir, message)
	if err != nil || note.path == "" {
		return nil, err
	}
	parts := make(map[int]struct{}, len(note.parts))
	for _, part := range note.parts {
		parts[part.id] = struct{}{}
	}
	return parts, nil
}

func parseAlbumNote(content string) (albumNote, error) {
	note := albumNote{content: content, lineEnding: "\n"}
	var started, ended bool
	var offset int
	for line := range strings.SplitAfterSeq(content, "\n") {
		start := offset
		offset += len(line)
		text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		switch {
		case text == albumStart && !started:
			started = true
			if strings.HasSuffix(line, "\r\n") {
				note.lineEnding = "\r\n"
			}
		case text == albumEnd && started && !ended:
			ended = true
			note.end = start
		case strings.HasPrefix(text, albumPart) && started && !ended:
			value, _ := strings.CutPrefix(text, albumPart)
			value, hasEnd := strings.CutSuffix(value, " -->")
			id, hash, hasHash := strings.Cut(value, " ")
			partID, err := strconv.Atoi(id)
			if err != nil || !hasEnd || !hasHash || partID <= 0 || strconv.Itoa(partID) != id ||
				(len(note.parts) > 0 && partID <= note.parts[len(note.parts)-1].id) {
				return albumNote{}, errAlbumMarkers
			}
			if hash != "-" {
				b, err := hex.DecodeString(hash)
				if err != nil || len(b) != sha256.Size {
					return albumNote{}, errAlbumMarkers
				}
			}
			note.parts = append(note.parts, storedAlbumPart{id: partID, offset: start, captionHash: hash})
		case strings.HasPrefix(text, "<!-- tgm2memo:album:"):
			return albumNote{}, errAlbumMarkers
		}
	}
	if !ended || len(note.parts) == 0 {
		return albumNote{}, errAlbumMarkers
	}
	return note, nil
}

func saveAlbumNote(dir string, items []albumNoteItem) error {
	if len(items) == 0 {
		return nil
	}
	ordered := slices.Clone(items)
	slices.SortFunc(ordered, func(a, b albumNoteItem) int { return cmp.Compare(a.Message.ID, b.Message.ID) })
	first := ordered[0].Message
	note, err := findAlbumNote(dir, first)
	if err != nil {
		return err
	}
	if note.path == "" {
		caption := ""
		for _, item := range ordered {
			if strings.TrimSpace(item.Message.Caption) != "" {
				caption = item.Message.Caption
				break
			}
		}

		label := fileTitle(first.Chat.Title)
		if label == "" {
			label = strconv.FormatInt(first.Chat.ID, 10)
		}
		date := time.Unix(int64(first.Date), 0).UTC().Format(time.DateOnly)
		target := filepath.Join(dir, date+"_"+label+albumSuffix(first))
		note = albumNote{content: albumEnd + "\n", lineEnding: "\n"}
		body := albumStart + "\n\n" + note.insert(ordered)
		content := obsidian.RenderAlbumNote(first, caption, body)
		return writeNoteAtomically(dir, target, content, func() error {
			_, err := os.Lstat(target)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err == nil {
				return errors.New("album note appeared while writing")
			}
			return err
		})
	}

	updated := note.insert(ordered)
	if updated == note.content {
		return nil
	}
	return writeNoteAtomically(dir, note.path, updated, func() error {
		info, err := os.Lstat(note.path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("album note is not a regular file")
		}
		current, err := os.ReadFile(note.path)
		if err != nil {
			return err
		}
		if string(current) != note.content {
			return errors.New("album note changed while writing")
		}
		return nil
	})
}

func (note albumNote) insert(items []albumNoteItem) string {
	captionHashes := make(map[string]bool, len(note.parts))
	seen := make(map[int]bool, len(note.parts)+len(items))
	for _, part := range note.parts {
		captionHashes[part.captionHash] = true
		seen[part.id] = true
	}

	var result strings.Builder
	var index, previous int
	for _, item := range items {
		message := item.Message
		if seen[message.ID] {
			continue
		}
		seen[message.ID] = true

		for index < len(note.parts) && note.parts[index].id < message.ID {
			index++
		}
		insertAt := note.end
		if index < len(note.parts) {
			insertAt = note.parts[index].offset
		}
		result.WriteString(note.content[previous:insertAt])
		previous = insertAt

		caption := strings.ReplaceAll(obsidian.RenderCaption(message), "\r\n", "\n")
		hash := "-"
		if caption != "" {
			hash = fmt.Sprintf("%x", sha256.Sum256([]byte(caption)))
			if captionHashes[hash] {
				caption = ""
			}
			captionHashes[hash] = true
		}
		body := item.AttachmentMarkdown
		if caption != "" {
			if message.ShowCaptionAboveMedia {
				body = caption + "\n\n" + body
			} else {
				body += "\n\n" + caption
			}
		}
		part := fmt.Sprintf("%s%d %s -->\n\n%s\n\n", albumPart, message.ID, hash, body)
		result.WriteString(strings.ReplaceAll(part, "\n", note.lineEnding))
	}
	result.WriteString(note.content[previous:])
	return result.String()
}
