package obsidian

import (
	"html"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"
)

func (renderer *noteRenderer) renderRichBlocks(blocks []models.RichBlock) string {
	var parts []string
	for _, block := range blocks {
		if part := renderer.renderRichBlock(block); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (renderer *noteRenderer) renderRichBlock(block models.RichBlock) string {
	switch {
	case block.RichBlockParagraph != nil:
		return markdown.richText(block.RichBlockParagraph.Text)
	case block.RichBlockSectionHeading != nil:
		heading := block.RichBlockSectionHeading
		return strings.Repeat("#", min(6, max(1, heading.Size))) + " " + markdown.richText(heading.Text)
	case block.RichBlockPreformatted != nil:
		pre := block.RichBlockPreformatted
		return codeBlock(plainText.richText(pre.Text), pre.Language)
	case block.RichBlockFooter != nil:
		return markdown.richText(block.RichBlockFooter.Text)
	case block.RichBlockMathematicalExpression != nil:
		return mathBlock(block.RichBlockMathematicalExpression.Expression)
	case block.RichBlockAnchor != nil:
		return anchor(block.RichBlockAnchor.Name)
	case block.Type == models.RichBlockTypeDivider:
		return "***"
	case block.RichBlockList != nil:
		return renderer.renderRichList(block.RichBlockList.Items)
	case block.RichBlockBlockQuotation != nil:
		quote := block.RichBlockBlockQuotation
		return blockquote(joinContent("\n\n", renderer.renderRichBlocks(quote.Blocks), renderOptionalRichText(quote.Credit)))
	case block.RichBlockPullQuotation != nil:
		quote := block.RichBlockPullQuotation
		return blockquote(joinContent("\n\n", markdown.richText(quote.Text), renderOptionalRichText(quote.Credit)))
	case block.RichBlockExpandableBlockQuotation != nil:
		quote := block.RichBlockExpandableBlockQuotation
		return callout("quote", "", joinContent("\n\n", markdown.richText(quote.Text), renderOptionalRichText(quote.Credit)), false)
	case block.RichBlockDetails != nil:
		details := block.RichBlockDetails
		return callout("note", markdown.richText(details.Summary), renderer.renderRichBlocks(details.Blocks), details.IsOpen)
	case block.RichBlockTable != nil:
		return renderRichTable(block.RichBlockTable)
	case block.RichBlockPhoto != nil, block.RichBlockAudio != nil, block.RichBlockVoiceNote != nil, block.RichBlockDocument != nil:
		attachment, caption := richAttachment(block)
		return joinContent("\n\n", renderer.renderAttachment(attachment), renderCaption(caption))
	case block.RichBlockVideo != nil:
		return renderCaption(block.RichBlockVideo.Caption)
	case block.RichBlockAnimation != nil:
		return renderCaption(block.RichBlockAnimation.Caption)
	case block.RichBlockMap != nil:
		return renderCaption(block.RichBlockMap.Caption)
	case block.RichBlockCollage != nil:
		collage := block.RichBlockCollage
		return joinContent("\n\n", renderer.renderRichBlocks(collage.Blocks), renderCaption(collage.Caption))
	case block.RichBlockSlideshow != nil:
		slideshow := block.RichBlockSlideshow
		return joinContent("\n\n", renderer.renderRichBlocks(slideshow.Blocks), renderCaption(slideshow.Caption))
	case block.RichBlockButtons != nil:
		var buttons []string
		for _, button := range block.RichBlockButtons.Buttons {
			buttons = append(buttons, markdown.richButton(button))
		}
		return joinContent(" · ", buttons...)
	case block.RichBlockThinking != nil:
		return markdown.richText(block.RichBlockThinking.Text)
	default:
		return ""
	}
}

func renderCaption(caption *models.RichBlockCaption) string {
	if caption == nil {
		return ""
	}
	return joinContent("\n\n", markdown.richText(caption.Text), renderOptionalRichText(caption.Credit))
}

func renderOptionalRichText(text *models.RichText) string {
	if text == nil {
		return ""
	}
	return markdown.richText(*text)
}

func (renderer *noteRenderer) renderRichList(items []models.RichBlockListItem) string {
	var output []string
	for _, item := range items {
		var parts []string
		for _, block := range item.Blocks {
			if content := renderer.renderRichBlock(block); content != "" {
				if len(parts) == 0 && block.Type == models.RichBlockTypeList {
					parts = append(parts, "")
				}
				parts = append(parts, content)
			}
		}
		body := strings.Join(parts, "\n\n")
		if body == "" {
			continue
		}
		prefix := "- "
		if item.Type == "1" && item.Value >= 0 && item.Value <= 999999999 {
			prefix = strconv.Itoa(item.Value) + ". "
		} else if item.Type != "" && item.Label != "" {
			body = markdown.literal(item.Label) + " " + body
		}
		indent := strings.Repeat(" ", len(prefix))
		if item.HasCheckbox {
			box := " "
			if item.IsChecked {
				box = "x"
			}
			prefix += "[" + box + "] "
		}
		lines := strings.Split(body, "\n")
		lines[0] = strings.TrimRight(prefix+lines[0], " ")
		for i := 1; i < len(lines); i++ {
			if lines[i] != "" {
				lines[i] = indent + lines[i]
			}
		}
		output = append(output, strings.Join(lines, "\n"))
	}
	return strings.Join(output, "\n")
}

func renderRichTable(table *models.RichBlockTable) string {
	if len(table.Cells) == 0 || len(table.Cells[0]) == 0 {
		return renderOptionalRichText(table.Caption)
	}
	header := table.Cells[0][0].IsHeader
	for i, row := range table.Cells {
		if len(row) != len(table.Cells[0]) {
			return renderHTMLTable(table)
		}
		for _, cell := range row {
			if cell.Colspan > 1 || cell.Rowspan > 1 || (i == 0 && cell.IsHeader != header) || (i > 0 && cell.IsHeader) {
				return renderHTMLTable(table)
			}
		}
	}

	var lines []string
	alignments := make([]string, len(table.Cells[0]))
	for column, cell := range table.Cells[0] {
		switch cell.Align {
		case "left":
			alignments[column] = ":---"
		case "right":
			alignments[column] = "---:"
		case "center":
			alignments[column] = ":---:"
		default:
			alignments[column] = "---"
		}
	}
	if !header {
		empty := make([]string, len(alignments))
		lines = append(lines, pipeRow(empty), pipeRow(alignments))
	}
	for index, row := range table.Cells {
		var cells []string
		for _, cell := range row {
			text := ""
			if cell.Text != nil {
				text = markdown.richText(*cell.Text)
			}
			cells = append(cells, tableCell(text))
		}
		lines = append(lines, pipeRow(cells))
		if index == 0 && header {
			lines = append(lines, pipeRow(alignments))
		}
	}
	return joinContent("\n\n", renderOptionalRichText(table.Caption), strings.Join(lines, "\n"))
}

func pipeRow(cells []string) string {
	return "| " + strings.Join(cells, " | ") + " |"
}

func tableCell(text string) string {
	var escaped strings.Builder
	backslashes := 0
	for _, char := range text {
		switch char {
		case '|':
			if backslashes%2 == 0 {
				escaped.WriteByte('\\')
			}
			escaped.WriteByte('|')
		case '\n':
			escaped.WriteString("<br>")
		default:
			escaped.WriteRune(char)
		}
		if char == '\\' {
			backslashes++
		} else {
			backslashes = 0
		}
	}
	return escaped.String()
}

func renderHTMLTable(table *models.RichBlockTable) string {
	lines := []string{"<table>"}
	if table.Caption != nil {
		lines = append(lines, "<caption>"+htmlText.richText(*table.Caption)+"</caption>")
	}
	for _, row := range table.Cells {
		var line strings.Builder
		line.WriteString("<tr>")
		for _, cell := range row {
			// A cell omitted by Telegram does not produce a visible cell.
			if cell.Text == nil {
				continue
			}
			tag := "td"
			if cell.IsHeader {
				tag = "th"
			}
			line.WriteString("<" + tag)
			if cell.Colspan > 1 {
				line.WriteString(" colspan=\"" + strconv.Itoa(cell.Colspan) + "\"")
			}
			if cell.Rowspan > 1 {
				line.WriteString(" rowspan=\"" + strconv.Itoa(cell.Rowspan) + "\"")
			}
			line.WriteString(">" + htmlText.richText(*cell.Text) + "</" + tag + ">")
		}
		line.WriteString("</tr>")
		lines = append(lines, line.String())
	}
	lines = append(lines, "</table>")
	return strings.Join(lines, "\n")
}

func (mode textMode) richText(text models.RichText) string {
	switch {
	case text.Array != nil:
		var output strings.Builder
		for _, part := range text.Array {
			output.WriteString(mode.richText(part))
		}
		return output.String()
	case text.RichTextBold != nil:
		return mode.wrap(mode.richText(text.RichTextBold.Text), "**", "strong")
	case text.RichTextItalic != nil:
		return mode.wrap(mode.richText(text.RichTextItalic.Text), "*", "em")
	case text.RichTextUnderline != nil:
		return mode.wrap(mode.insideHTML().richText(text.RichTextUnderline.Text), "", "u")
	case text.RichTextStrikethrough != nil:
		return mode.wrap(mode.richText(text.RichTextStrikethrough.Text), "~~", "s")
	case text.RichTextSubscript != nil:
		return mode.wrap(mode.insideHTML().richText(text.RichTextSubscript.Text), "", "sub")
	case text.RichTextSuperscript != nil:
		return mode.wrap(mode.insideHTML().richText(text.RichTextSuperscript.Text), "", "sup")
	case text.RichTextMarked != nil:
		return mode.wrap(mode.richText(text.RichTextMarked.Text), "==", "mark")
	case text.RichTextSpoiler != nil:
		return mode.richText(text.RichTextSpoiler.Text)
	case text.RichTextDateTime != nil:
		return mode.richText(text.RichTextDateTime.Text)
	case text.RichTextTextMention != nil:
		mention := text.RichTextTextMention
		label := mode.richText(mention.Text)
		if mention.User == nil {
			return label
		}
		return mode.link(label, "tg://user?id="+strconv.FormatInt(mention.User.ID, 10))
	case text.RichTextCode != nil:
		return mode.code(plainText.richText(text.RichTextCode.Text))
	case text.RichTextCustomEmoji != nil:
		return mode.literal(text.RichTextCustomEmoji.AlternativeText)
	case text.RichTextMathematicalExpression != nil:
		expression := text.RichTextMathematicalExpression.Expression
		if mode == markdown && expression != "" && !strings.ContainsAny(expression, "$\r\n") {
			return "$" + expression + "$"
		}
		return mode.literal(expression)
	case text.RichTextURL != nil:
		link := text.RichTextURL
		return mode.link(mode.richText(link.Text), link.URL)
	case text.RichTextEmailAddress != nil:
		email := text.RichTextEmailAddress
		return mode.link(mode.richText(email.Text), "mailto:"+email.EmailAddress)
	case text.RichTextPhoneNumber != nil:
		phone := text.RichTextPhoneNumber
		return mode.link(mode.richText(phone.Text), "tel:"+phone.PhoneNumber)
	case text.RichTextBankCardNumber != nil:
		return mode.richText(text.RichTextBankCardNumber.Text)
	case text.RichTextMention != nil:
		return mode.richText(text.RichTextMention.Text)
	case text.RichTextHashtag != nil:
		return mode.richText(text.RichTextHashtag.Text)
	case text.RichTextCashtag != nil:
		return mode.richText(text.RichTextCashtag.Text)
	case text.RichTextBotCommand != nil:
		return mode.richText(text.RichTextBotCommand.Text)
	case text.RichTextButton != nil:
		return mode.richButton(text.RichTextButton.Button)
	case text.RichTextAnchor != nil:
		if mode != plainText {
			return anchor(text.RichTextAnchor.Name)
		}
		return ""
	case text.RichTextAnchorLink != nil:
		link := text.RichTextAnchorLink
		return mode.link(mode.richText(link.Text), "#"+link.AnchorName)
	case text.RichTextReference != nil:
		ref := text.RichTextReference
		if mode == plainText {
			return mode.richText(ref.Text)
		}
		return anchor(ref.Name) + mode.richText(ref.Text)
	case text.RichTextReferenceLink != nil:
		link := text.RichTextReferenceLink
		return mode.link(mode.richText(link.Text), "#"+link.ReferenceName)
	default:
		return mode.literal(text.PlainText)
	}
}

func (mode textMode) richButton(button models.RichMessageButton) string {
	label := mode.richText(button.Text)
	switch {
	case button.URL != "":
		return mode.link(label, button.URL)
	case button.WebApp != nil:
		return mode.link(label, button.WebApp.URL)
	case button.LoginURL != nil:
		return mode.link(label, button.LoginURL.URL)
	default:
		return label
	}
}

func anchor(name string) string {
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return ""
	}
	return "<a id=\"" + html.EscapeString(name) + "\"></a>"
}

func mathBlock(expression string) string {
	if expression == "" {
		return ""
	}
	if strings.Contains(expression, "$$") {
		return codeBlock(expression, "")
	}
	return "$$\n" + expression + "\n$$"
}
