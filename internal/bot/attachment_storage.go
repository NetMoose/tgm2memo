package bot

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/NetMoose/tgm2memo/internal/obsidian"
	"github.com/go-telegram/bot/models"
)

const telegramDownloadLimit int64 = 20 * 1024 * 1024

var (
	errAttachmentTooLarge = errors.New("Telegram не позволяет скачать файл больше 20 МБ")
	errAttachmentMissing  = errors.New("Telegram не предоставил файл")
	errAttachmentExpired  = errors.New("Telegram file download path expired")
)

func (client telegramClient) saveAttachment(ctx context.Context, dir string, attachment obsidian.Attachment) (obsidian.Resource, error) {
	var reason error
	for _, file := range attachment.Candidates {
		if err := ctx.Err(); err != nil {
			return obsidian.Resource{}, err
		}
		if file.Size > telegramDownloadLimit {
			reason = errAttachmentTooLarge
			continue
		}
		saved, err := client.saveFileCandidate(ctx, dir, attachment, file)
		switch {
		case err == nil:
			return obsidian.Resource{Filename: saved}, nil
		case errors.Is(err, errAttachmentTooLarge), errors.Is(err, errAttachmentMissing):
			reason = err
		default:
			return obsidian.Resource{}, err
		}
	}
	if reason == nil {
		reason = errAttachmentMissing
	}
	return obsidian.Resource{Reason: reason.Error()}, nil
}

func (client telegramClient) saveFileCandidate(ctx context.Context, dir string, attachment obsidian.Attachment, candidate obsidian.FileCandidate) (string, error) {
	apiURL, err := url.Parse(client.endpoint)
	if err != nil || apiURL.Host == "" || !strings.HasSuffix(apiURL.Path, "/getUpdates") {
		return "", errors.New("invalid Telegram file API endpoint")
	}
	botPath := strings.TrimSuffix(apiURL.Path, "/getUpdates")
	botEscapedPath := strings.TrimSuffix(apiURL.EscapedPath(), "/getUpdates")
	apiURL.Path = botPath + "/getFile"
	apiURL.RawPath = botEscapedPath + "/getFile"
	for range 2 {
		filePath, size, err := client.getAttachmentPath(ctx, apiURL.String(), candidate.ID)
		if err != nil {
			return "", err
		}
		if size == 0 {
			size = candidate.Size
		}
		if size > telegramDownloadLimit {
			return "", errAttachmentTooLarge
		}
		download := *apiURL
		download.Path = "/file" + botPath + "/" + filePath
		download.RawPath = "/file" + botEscapedPath + "/" + (&url.URL{Path: filePath}).EscapedPath()
		file, err := client.downloadAttachment(ctx, download.String(), dir, attachment, filePath, size)
		if !errors.Is(err, errAttachmentExpired) {
			return file, err
		}
	}
	return "", errAttachmentMissing
}

func (client telegramClient) getAttachmentPath(ctx context.Context, endpoint, fileID string) (string, int64, error) {
	params, _ := json.Marshal(struct {
		ID string `json:"file_id"`
	}{ID: fileID})
	response, err := client.attachmentRequest(ctx, http.MethodPost, endpoint, bytes.NewReader(params))
	if err != nil {
		return "", 0, err
	}
	defer response.Body.Close()

	var payload struct {
		OK          bool        `json:"ok"`
		Result      models.File `json:"result"`
		ErrorCode   int         `json:"error_code"`
		Description string      `json:"description"`
		Parameters  struct {
			RetryAfter int64 `json:"retry_after"`
		} `json:"parameters"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&payload)
	if ctx.Err() != nil {
		return "", 0, ctx.Err()
	}
	code := payload.ErrorCode
	if code == 0 {
		code = response.StatusCode
	}
	if code != http.StatusOK {
		description := strings.ToLower(payload.Description)
		switch {
		case code == http.StatusRequestEntityTooLarge, code == http.StatusBadRequest && strings.Contains(description, "file is too big"):
			return "", 0, errAttachmentTooLarge
		case code == http.StatusBadRequest && (strings.Contains(description, "wrong file identifier") ||
			strings.Contains(description, "wrong remote file identifier") ||
			strings.Contains(description, "file_id not found") || strings.Contains(description, "invalid file_id") ||
			strings.Contains(description, "file not found")):
			return "", 0, errAttachmentMissing
		}
		delay := payload.Parameters.RetryAfter
		if delay <= 0 {
			delay, _ = strconv.ParseInt(response.Header.Get("Retry-After"), 10, 64)
		}
		return "", 0, &telegramError{method: "getFile", code: code, retryAfter: attachmentRetryDelay(delay)}
	}
	if decodeErr != nil || !payload.OK {
		return "", 0, errors.New("invalid Telegram getFile response")
	}
	filePath := payload.Result.FilePath
	if filePath == "" {
		return "", 0, errAttachmentMissing
	}
	if !validTelegramFilePath(filePath) {
		return "", 0, errors.New("invalid Telegram file download path")
	}
	return filePath, payload.Result.FileSize, nil
}

func validTelegramFilePath(filePath string) bool {
	if strings.ContainsRune(filePath, '\\') || strings.IndexFunc(filePath, unicode.IsControl) >= 0 {
		return false
	}
	for component := range strings.SplitSeq(filePath, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return true
}

func (client telegramClient) attachmentRequest(ctx context.Context, method, endpoint string, body io.Reader) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("cannot create Telegram file request")
	}
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Telegram file network error")
	}
	return response, nil
}

func attachmentRetryDelay(seconds int64) time.Duration {
	if seconds <= 0 || seconds > int64((1<<63-1)/time.Second) {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

func (client telegramClient) downloadAttachment(ctx context.Context, endpoint, dir string, attachment obsidian.Attachment, filePath string, expectedSize int64) (string, error) {
	response, err := client.attachmentRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNotFound, http.StatusGone:
		return "", errAttachmentExpired
	case http.StatusRequestEntityTooLarge:
		return "", errAttachmentTooLarge
	case http.StatusOK:
	default:
		delay, _ := strconv.ParseInt(response.Header.Get("Retry-After"), 10, 64)
		return "", &telegramError{method: "file download", code: response.StatusCode, retryAfter: attachmentRetryDelay(delay)}
	}
	if response.ContentLength > telegramDownloadLimit {
		return "", errAttachmentTooLarge
	}

	payload := bufio.NewReader(io.LimitReader(response.Body, telegramDownloadLimit+1))
	sample, err := payload.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("cannot read Telegram file")
	}
	extension := attachmentExtension(sample, attachment.Name, attachment.MIMEType, filePath)
	temp, err := os.CreateTemp(dir, ".tgm2memo-resource-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	digest := sha256.New()
	written, err := io.Copy(io.MultiWriter(temp, digest), payload)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", errors.New("cannot complete Telegram file transfer")
	}
	if written > telegramDownloadLimit {
		return "", errAttachmentTooLarge
	}
	if expectedSize > 0 && written != expectedSize {
		return "", errors.New("incomplete Telegram file")
	}
	if err := temp.Sync(); err != nil {
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	hash := fmt.Sprintf("%x", digest.Sum(nil))
	return publishAttachment(dir, temp.Name(), hash, extension)
}

func publishAttachment(dir, tempPath, hash, extension string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	target := hash + extension
	for _, entry := range entries {
		name := entry.Name()
		foundExtension, matched := strings.CutPrefix(name, hash)
		if !matched || safeAttachmentExtension("file"+foundExtension) != foundExtension || !strings.HasPrefix(foundExtension, ".") {
			continue
		}
		if !entry.Type().IsRegular() {
			if name == target {
				return "", errors.New("resource path exists and is not a regular file")
			}
			continue
		}
		existing, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		digest := sha256.New()
		size, err := io.Copy(digest, io.LimitReader(existing, telegramDownloadLimit+1))
		closeErr := existing.Close()
		if err := errors.Join(err, closeErr); err != nil {
			return "", err
		}
		if size <= telegramDownloadLimit && fmt.Sprintf("%x", digest.Sum(nil)) == hash {
			return name, nil
		}
		if name == target {
			return "", errors.New("existing resource content does not match its file name")
		}
	}
	if err := os.Rename(tempPath, filepath.Join(dir, target)); err != nil {
		return "", err
	}
	return target, nil
}

func attachmentExtension(sample []byte, originalName, declaredMIME, filePath string) string {
	detected, _, _ := mime.ParseMediaType(http.DetectContentType(sample))
	if ext := knownAttachmentExtension(detected); ext != "" {
		return ext
	}
	declared, _, _ := mime.ParseMediaType(declaredMIME)
	if ext := knownAttachmentExtension(declared); ext != "" {
		return ext
	}
	if ext := safeAttachmentExtension(originalName); ext != "" {
		return ext
	}
	if ext := safeAttachmentExtension(filePath); ext != "" {
		if ext == ".oga" {
			return ".ogg"
		}
		return ext
	}
	return ".bin"
}

func knownAttachmentExtension(mediaType string) string {
	switch mediaType {
	case "image/avif":
		return ".avif"
	case "image/bmp":
		return ".bmp"
	case "image/gif":
		return ".gif"
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/svg+xml":
		return ".svg"
	case "image/webp":
		return ".webp"
	case "application/pdf":
		return ".pdf"
	case "application/ogg", "audio/ogg":
		return ".ogg"
	case "audio/aac":
		return ".aac"
	case "audio/flac":
		return ".flac"
	case "audio/mp4", "audio/x-m4a":
		return ".m4a"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wave", "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/webm":
		return ".webm"
	default:
		return ""
	}
}

func safeAttachmentExtension(name string) string {
	extension := strings.ToLower(path.Ext(name))
	if len(extension) < 2 || len(extension) > 11 {
		return ""
	}
	for _, char := range extension[1:] {
		if !(char >= 'a' && char <= 'z') && !(char >= '0' && char <= '9') {
			return ""
		}
	}
	return extension
}
