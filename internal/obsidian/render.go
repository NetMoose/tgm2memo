package obsidian

import (
	"html"
	"net/url"
	"sort"
	"strings"
	"unicode"

	"github.com/go-telegram/bot/models"
)

// RenderNote converts a Telegram message to Obsidian Markdown with YAML properties.
func RenderNote(message *models.Message) string {
	body := renderBody(message)
	if body == "" {
		return ""
	}
	return frontmatter(message, noteTitle(message)) + body
}

// RenderNoteWithAttachments renders a message using the results of its file downloads.
func RenderNoteWithAttachments(message *models.Message, resources map[string]Resource) string {
	if len(resources) == 0 {
		return RenderNote(message)
	}
	renderer := noteRenderer{resources: resources}
	attachment := messageAttachment(message)
	if len(attachment.Candidates) != 0 {
		renderer.topLevelID = attachment.Candidates[0].ID
	}
	body := renderer.renderBody(message)
	if !renderer.topLevelRendered {
		media := renderer.renderAttachment(attachment)
		if message.ShowCaptionAboveMedia {
			body = joinContent("\n\n", body, media)
		} else {
			body = joinContent("\n\n", media, body)
		}
	}
	if body == "" {
		return ""
	}
	title := noteTitle(message)
	if title == "" {
		for _, attachment := range Attachments(message) {
			if _, ok := resources[attachment.Candidates[0].ID]; ok {
				title = attachment.label()
				break
			}
		}
	}
	return frontmatter(message, title) + body
}

// RenderAlbumNote wraps a collected album body in the source message's metadata.
func RenderAlbumNote(message *models.Message, caption, body string) string {
	title := firstTextLine(caption)
	if title == "" {
		title = noteTitle(message)
	}
	if title == "" {
		title = "Фотоальбом"
	}
	return frontmatter(message, title) + body
}

// RenderCaption preserves the formatting of a Telegram message caption.
func RenderCaption(message *models.Message) string {
	return renderEntities(message.Caption, message.CaptionEntities)
}

type noteRenderer struct {
	resources        map[string]Resource
	topLevelID       string
	topLevelRendered bool
}

func (renderer *noteRenderer) renderAttachment(attachment Attachment) string {
	if len(attachment.Candidates) == 0 {
		return ""
	}
	id := attachment.Candidates[0].ID
	body := RenderAttachment(attachment, renderer.resources[id])
	if id == renderer.topLevelID && body != "" {
		renderer.topLevelRendered = true
	}
	return body
}

func renderBody(message *models.Message) string {
	return (&noteRenderer{}).renderBody(message)
}

func (renderer *noteRenderer) renderBody(message *models.Message) string {
	if message.RichMessage != nil {
		if note := renderer.renderRichBlocks(message.RichMessage.Blocks); note != "" {
			return note
		}
	}

	if message.Text == "" {
		return RenderCaption(message)
	}

	note := renderEntities(message.Text, message.Entities)
	if preview := message.LinkPreviewOptions; preview != nil && preview.URL != nil && *preview.URL != "" {
		alreadyLinked := strings.Contains(message.Text, *preview.URL)
		for _, entity := range message.Entities {
			alreadyLinked = alreadyLinked || entity.URL == *preview.URL
		}
		if destination := safeLink(*preview.URL); !alreadyLinked && destination != "" {
			note += "\n\n<" + destination + ">"
		}
	}
	return note
}

type entityRange struct {
	entity models.MessageEntity
	start  int
	end    int
	nested []*entityRange
}

func renderEntities(text string, entities []models.MessageEntity) string {
	if len(entities) == 0 {
		return markdown.literal(text)
	}

	// Telegram ranges count UTF-16 code units. Only rune boundaries map to UTF-8 bytes.
	positions := make(map[int]int)
	offset := 0
	for index, char := range text {
		positions[offset] = index
		offset++
		if char > 0xffff {
			offset++
		}
	}
	positions[offset] = len(text)

	var ranges []*entityRange
	for _, entity := range entities {
		start, validStart := positions[entity.Offset]
		end, validEnd := positions[entity.Offset+entity.Length]
		if validStart && validEnd && entity.Length > 0 && end > start {
			ranges = append(ranges, &entityRange{entity: entity, start: start, end: end})
		}
	}
	sort.SliceStable(ranges, func(i, j int) bool {
		if ranges[i].start == ranges[j].start {
			return ranges[i].end > ranges[j].end
		}
		return ranges[i].start < ranges[j].start
	})

	root := entityRange{end: len(text)}
	parents := []*entityRange{&root}
	for _, span := range ranges {
		for len(parents) > 1 && span.start >= parents[len(parents)-1].end {
			parents = parents[:len(parents)-1]
		}
		parent := parents[len(parents)-1]
		if span.end <= parent.end {
			parent.nested = append(parent.nested, span)
			parents = append(parents, span)
		}
	}
	return markdown.renderEntityContents(text, &root)
}

func (mode textMode) renderEntityContents(text string, span *entityRange) string {
	var result strings.Builder
	position := span.start
	previousBlock := false
	appendPart := func(part string, block bool) {
		if part == "" {
			return
		}
		if mode == markdown && (block || previousBlock) && result.Len() > 0 {
			part = strings.TrimLeft(part, "\n")
			if part == "" {
				return
			}
			current := result.String()
			if !strings.HasSuffix(current, "\n\n") {
				if !strings.HasSuffix(current, "\n") {
					result.WriteByte('\n')
				}
				result.WriteByte('\n')
			}
		}
		result.WriteString(part)
		previousBlock = block
	}
	for _, child := range span.nested {
		appendPart(mode.literal(text[position:child.start]), false)
		value, block := mode.renderEntity(text, child)
		appendPart(value, block)
		position = child.end
	}
	appendPart(mode.literal(text[position:span.end]), false)
	return result.String()
}

func (mode textMode) renderEntity(text string, span *entityRange) (string, bool) {
	entity := span.entity
	raw := text[span.start:span.end]
	if entity.Type == models.MessageEntityTypeCode {
		return mode.code(raw), false
	}
	if entity.Type == models.MessageEntityTypePre {
		return codeBlock(raw, entity.Language), true
	}
	contentMode := mode
	if entity.Type == models.MessageEntityTypeUnderline {
		contentMode = mode.insideHTML()
	}
	value := contentMode.renderEntityContents(text, span)
	switch entity.Type {
	case models.MessageEntityTypeBold:
		return mode.wrap(value, "**", "strong"), false
	case models.MessageEntityTypeItalic:
		return mode.wrap(value, "*", "em"), false
	case models.MessageEntityTypeUnderline:
		return mode.wrap(value, "", "u"), false
	case models.MessageEntityTypeStrikethrough:
		return mode.wrap(value, "~~", "s"), false
	case models.MessageEntityTypeSpoiler:
		return value, false
	case models.MessageEntityTypeTextLink:
		return mode.link(value, entity.URL), false
	case models.MessageEntityTypeURL:
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		return mode.link(value, raw), false
	case models.MessageEntityTypeEmail:
		return mode.link(value, "mailto:"+raw), false
	case models.MessageEntityTypePhoneNumber:
		return mode.link(value, "tel:"+raw), false
	case models.MessageEntityTypeBlockquote:
		return blockquote(value), true
	case models.MessageEntityTypeExpandableBlockquote:
		return callout("quote", "", value, false), true
	default:
		return value, false
	}
}

type textMode int

const (
	markdown textMode = iota
	htmlText
	plainText
)

func (mode textMode) insideHTML() textMode {
	if mode == markdown {
		return htmlText
	}
	return mode
}

func (mode textMode) literal(value string) string {
	switch mode {
	case htmlText:
		return strings.ReplaceAll(html.EscapeString(value), "\n", "<br>")
	case plainText:
		return value
	}

	var out strings.Builder
	lineStart := true
	indentOrDigits := true
	seenDigits := false
	for _, char := range value {
		if strings.ContainsRune("\\`*_[]<>~|&$%", char) ||
			(lineStart && strings.ContainsRune("#-+=", char)) ||
			(indentOrDigits && seenDigits && (char == '.' || char == ')')) {
			out.WriteByte('\\')
		}
		out.WriteRune(char)
		switch {
		case char == '\n':
			lineStart, indentOrDigits, seenDigits = true, true, false
		case char >= '0' && char <= '9':
			lineStart, seenDigits = false, true
		case char == ' ' || char == '\t':
			indentOrDigits = indentOrDigits && !seenDigits
		default:
			lineStart, indentOrDigits = false, false
		}
	}
	return out.String()
}

func (mode textMode) wrap(text, marker, tag string) string {
	if mode == plainText || strings.TrimSpace(text) == "" {
		return text
	}
	if mode == htmlText || marker == "" {
		return "<" + tag + ">" + text + "</" + tag + ">"
	}
	core := strings.TrimFunc(text, unicode.IsSpace)
	start := len(text) - len(strings.TrimLeftFunc(text, unicode.IsSpace))
	return text[:start] + marker + core + marker + text[start+len(core):]
}

func (mode textMode) link(text, destination string) string {
	if mode == plainText {
		return text
	}
	destination = safeLink(destination)
	if destination == "" {
		return text
	}
	if mode == htmlText {
		return "<a href=\"" + html.EscapeString(destination) + "\">" + text + "</a>"
	}
	return "[" + text + "](<" + destination + ">)"
}

func safeLink(destination string) string {
	if strings.ContainsAny(destination, "\r\n\t") {
		return ""
	}
	destination = strings.NewReplacer(" ", "%20", "<", "%3C", ">", "%3E", "\\", "%5C").Replace(destination)
	parsed, err := url.Parse(destination)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if parsed.Host != "" {
			return destination
		}
	case "tg", "mailto", "tel":
		return destination
	case "":
		if strings.HasPrefix(destination, "#") && parsed.Fragment != "" {
			return destination
		}
	}
	return ""
}

func (mode textMode) code(text string) string {
	if mode == plainText {
		return text
	}
	if mode == htmlText {
		return "<code>" + mode.literal(text) + "</code>"
	}
	marker := codeDelimiter(text, 1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") ||
		(strings.HasPrefix(text, " ") && strings.HasSuffix(text, " ") && strings.TrimSpace(text) != "") {
		text = " " + text + " "
	}
	return marker + text + marker
}

func codeBlock(text, language string) string {
	marker := codeDelimiter(text, 3)
	language, _, _ = strings.Cut(strings.TrimSpace(language), "\n")
	if strings.ContainsAny(language, "`\r") {
		language = ""
	}
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return marker + language + "\n" + text + marker
}

func codeDelimiter(text string, minimum int) string {
	run, longest := 0, 0
	for _, char := range text {
		if char == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(minimum, longest+1))
}

func blockquote(body string) string {
	lines := strings.Split(body, "\n")
	for index, line := range lines {
		lines[index] = ">"
		if line != "" {
			lines[index] += " " + line
		}
	}
	return strings.Join(lines, "\n")
}

func callout(kind, title, body string, open bool) string {
	header := "[!" + kind + "]"
	if open {
		header += "+"
	} else {
		header += "-"
	}
	if title != "" {
		header += " " + strings.ReplaceAll(title, "\n", " ")
	}
	return blockquote(joinContent("\n", header, body))
}

func joinContent(separator string, parts ...string) string {
	var content []string
	for _, part := range parts {
		if part != "" {
			content = append(content, part)
		}
	}
	return strings.Join(content, separator)
}
