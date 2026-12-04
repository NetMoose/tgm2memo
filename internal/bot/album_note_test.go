package bot

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"
)

func albumItem(id int, caption string) albumNoteItem {
	return albumNoteItem{
		Message: &models.Message{
			ID:   id,
			Chat: models.Chat{ID: -1001, Type: models.ChatTypeGroup, Title: "NetMoose Memo"},
			Date: 1796342400, Caption: caption, MediaGroupID: "album-1",
		},
		AttachmentMarkdown: "![Фото](photo-" + strconv.Itoa(id) + ".jpg)",
	}
}

func savedAlbum(t *testing.T, dir string) (string, string) {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("want exactly one album note, got %v, %v", files, err)
	}
	path := filepath.Join(dir, files[0].Name())
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, string(data)
}

func TestAlbumNoteSortsPartsAndKeepsCaptions(t *testing.T) {
	dir := t.TempDir()
	first, second, third := albumItem(10, "Общая подпись"), albumItem(11, "Общая подпись"), albumItem(12, "Подпись третьего снимка")
	first.Message.CaptionEntities = []models.MessageEntity{{Type: models.MessageEntityTypeBold, Offset: 0, Length: 5}}
	second.Message.CaptionEntities = first.Message.CaptionEntities
	if err := saveAlbumNote(dir, []albumNoteItem{third, second, first}); err != nil {
		t.Fatal(err)
	}
	path, contents := savedAlbum(t, dir)
	if !strings.HasPrefix(filepath.Base(path), "2026-12-04_NetMoose Memo_album-") ||
		!strings.Contains(contents, "title: \"Общая подпись\"") {
		t.Errorf("album filename/metadata missing: %s\n%s", path, contents)
	}
	a, b, c := strings.Index(contents, first.AttachmentMarkdown), strings.Index(contents, second.AttachmentMarkdown), strings.Index(contents, third.AttachmentMarkdown)
	if !(a >= 0 && a < b && b < c) {
		t.Errorf("photos in wrong order:\n%s", contents)
	}
	if strings.Count(contents, "**Общая** подпись") != 1 || !strings.Contains(contents, third.AttachmentMarkdown+"\n\nПодпись третьего снимка") {
		t.Errorf("captions not preserved:\n%s", contents)
	}
}

func TestAlbumNoteInsertsLatePhotoAndKeepsUserChanges(t *testing.T) {
	dir := t.TempDir()
	second, fourth := albumItem(11, "Общая подпись"), albumItem(13, "")
	if err := saveAlbumNote(dir, []albumNoteItem{fourth, second}); err != nil {
		t.Fatal(err)
	}
	path, contents := savedAlbum(t, dir)
	contents = strings.Replace(contents, second.AttachmentMarkdown, second.AttachmentMarkdown+"\n\nПометка пользователя к фото", 1) + "\nМой текст после альбома.\n"
	contents = strings.ReplaceAll(contents, "\n", "\r\n")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	lateFirst, lateThird := albumItem(10, "Общая подпись"), albumItem(12, "Подпись\r\nтретьего снимка")
	lateFirst.Message.Chat.Title = "Новое название"
	lateFirst.Message.Date -= 86400
	if err := saveAlbumNote(dir, []albumNoteItem{lateThird, second, lateFirst}); err != nil {
		t.Fatal(err)
	}
	pathAfter, updated := savedAlbum(t, dir)
	if path != pathAfter {
		t.Fatalf("album was renamed on late delivery: %s != %s", path, pathAfter)
	}
	parts, err := existingAlbumParts(dir, lateFirst.Message)
	if err != nil || len(parts) != 4 {
		t.Fatalf("previously saved parts were not found: %v, %v", parts, err)
	}
	a, b, c, d := strings.Index(updated, lateFirst.AttachmentMarkdown), strings.Index(updated, second.AttachmentMarkdown), strings.Index(updated, lateThird.AttachmentMarkdown), strings.Index(updated, fourth.AttachmentMarkdown)
	if !(a >= 0 && a < b && b < c && c < d) ||
		!strings.Contains(updated, "Пометка пользователя к фото") || !strings.HasSuffix(updated, "\r\nМой текст после альбома.\r\n") ||
		!strings.Contains(updated, "Подпись\r\nтретьего снимка") ||
		strings.Count(updated, "Общая подпись") != 2 {
		t.Errorf("late photo misplaced or original content changed:\n%s", updated)
	}
	if err := saveAlbumNote(dir, []albumNoteItem{lateThird, second, lateFirst}); err != nil {
		t.Fatal(err)
	}
	_, afterReplay := savedAlbum(t, dir)
	if afterReplay != updated {
		t.Errorf("replayed parts changed the note:\n%s", afterReplay)
	}
}

func TestAlbumNoteProtectsDamagedUserFile(t *testing.T) {
	dir := t.TempDir()
	if err := saveAlbumNote(dir, []albumNoteItem{albumItem(11, "Подпись")}); err != nil {
		t.Fatal(err)
	}
	path, _ := savedAlbum(t, dir)
	const edited = "---\ntitle: Мои правки\n---\n\nПользователь заменил исходный текст.\n"
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveAlbumNote(dir, []albumNoteItem{albumItem(10, "")}); err == nil {
		t.Fatal("damaged album markers were not diagnosed")
	}
	_, current := savedAlbum(t, dir)
	if current != edited {
		t.Errorf("damaged note was overwritten:\n%s", current)
	}
}
