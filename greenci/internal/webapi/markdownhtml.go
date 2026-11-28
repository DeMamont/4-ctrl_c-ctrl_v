package webapi

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// markdownToHTML renders the subset of GitHub-flavoured Markdown that
// greenci.ToMarkdown emits (headings, block quotes, tables, fenced code,
// bullet lists, inline code and bold).
//
// It lives in Go on purpose: the dashboard shows a review comment exactly as
// GitHub would, and the frontend is not allowed to parse Markdown. Everything is
// HTML-escaped first, so a snippet containing `&&`, `=>` or `<T>` can never
// inject markup.
func markdownToHTML(markdown string) string {
	lines := strings.Split(strings.ReplaceAll(markdown, "\r\n", "\n"), "\n")

	var b strings.Builder
	for i := 0; i < len(lines); i++ {
		line := lines[i]

		switch {
		case strings.HasPrefix(strings.TrimSpace(line), "```"):
			// Fenced block: emit verbatim (escaped) until the closing fence.
			body, next := fencedBlock(lines, i)
			b.WriteString("<pre class=\"md-code\"><code>")
			b.WriteString(html.EscapeString(body))
			b.WriteString("</code></pre>\n")
			i = next
			continue

		case isTableStart(lines, i):
			header, rows, next := table(lines, i)
			writeTable(&b, header, rows)
			i = next
			continue

		case strings.HasPrefix(line, "### "):
			b.WriteString("<h4>" + inline(strings.TrimPrefix(line, "### ")) + "</h4>\n")
			continue
		case strings.HasPrefix(line, "## "):
			b.WriteString("<h3>" + inline(strings.TrimPrefix(line, "## ")) + "</h3>\n")
			continue
		case strings.HasPrefix(line, "# "):
			b.WriteString("<h2>" + inline(strings.TrimPrefix(line, "# ")) + "</h2>\n")
			continue

		case strings.HasPrefix(line, "> "):
			quote := []string{strings.TrimPrefix(line, "> ")}
			for i+1 < len(lines) && strings.HasPrefix(lines[i+1], "> ") {
				i++
				quote = append(quote, strings.TrimPrefix(lines[i], "> "))
			}
			b.WriteString("<blockquote>" + inline(strings.Join(quote, " ")) + "</blockquote>\n")
			continue

		case isBullet(line):
			b.WriteString("<ul>\n")
			for i < len(lines) && isBullet(lines[i]) {
				b.WriteString("<li>" + inline(bulletText(lines[i])) + "</li>\n")
				i++
			}
			b.WriteString("</ul>\n")
			i--
			continue

		case strings.TrimSpace(line) == "":
			continue
		}

		// Paragraph: keep hard-wrapped lines together.
		para := []string{line}
		for i+1 < len(lines) && isParagraphLine(lines[i+1]) {
			i++
			para = append(para, lines[i])
		}
		b.WriteString("<p>" + inline(strings.Join(para, " ")) + "</p>\n")
	}
	return b.String()
}

func fencedBlock(lines []string, start int) (body string, end int) {
	var collected []string
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
			return strings.Join(collected, "\n"), i
		}
		collected = append(collected, lines[i])
	}
	return strings.Join(collected, "\n"), len(lines) - 1
}

func isTableStart(lines []string, i int) bool {
	if i+1 >= len(lines) {
		return false
	}
	if !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
		return false
	}
	return isTableSeparator(lines[i+1])
}

func isTableSeparator(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") {
		return false
	}
	for _, cell := range splitRow(trimmed) {
		cell = strings.TrimSpace(cell)
		if cell == "" {
			continue
		}
		if strings.Trim(cell, ":-") != "" {
			return false
		}
	}
	return true
}

func table(lines []string, start int) (header []string, rows [][]string, end int) {
	header = splitRow(lines[start])
	i := start + 2
	for ; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(trimmed, "|") {
			break
		}
		rows = append(rows, splitRow(trimmed))
	}
	return header, rows, i - 1
}

// splitRow splits a `| a | b |` row into its cells.
func splitRow(line string) []string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	cells := strings.Split(trimmed, "|")
	for i := range cells {
		cells[i] = strings.TrimSpace(cells[i])
	}
	return cells
}

func writeTable(b *strings.Builder, header []string, rows [][]string) {
	if len(header) == 0 {
		return
	}
	b.WriteString("<table class=\"md-table\">\n<thead><tr>")
	for _, cell := range header {
		b.WriteString("<th>" + inline(cell) + "</th>")
	}
	b.WriteString("</tr></thead>\n<tbody>\n")
	for _, row := range rows {
		b.WriteString("<tr>")
		for i, cell := range row {
			if i >= len(header) {
				break
			}
			b.WriteString("<td>" + inline(cell) + "</td>")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
}

func isBullet(line string) bool {
	trimmed := strings.TrimLeft(line, " ")
	if trimmed == line && strings.HasPrefix(line, " ") {
		return false
	}
	return strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ")
}

func bulletText(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	return strings.TrimPrefix(strings.TrimPrefix(trimmed, "- "), "* ")
}

func isParagraphLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	for _, prefix := range []string{"```", "|", "#", "> ", "- ", "* "} {
		if strings.HasPrefix(trimmed, prefix) {
			return false
		}
	}
	return true
}

var (
	inlineCodeRe = regexp.MustCompile("`([^`]+)`")
	boldRe       = regexp.MustCompile(`\*\*([^*]+)\*\*`)
)

// inline escapes HTML and then applies the two inline spans the review comment
// uses. Code spans are lifted out first so `**` inside a snippet can never be
// mistaken for emphasis, then restored.
func inline(text string) string {
	escaped := html.EscapeString(text)

	var codes []string
	escaped = inlineCodeRe.ReplaceAllStringFunc(escaped, func(match string) string {
		codes = append(codes, "<code>"+strings.Trim(match, "`")+"</code>")
		return codePlaceholder(len(codes) - 1)
	})

	escaped = boldRe.ReplaceAllString(escaped, "<strong>$1</strong>")

	for i, code := range codes {
		escaped = strings.ReplaceAll(escaped, codePlaceholder(i), code)
	}
	return escaped
}

// codePlaceholder marks a lifted code span. NUL cannot appear in the escaped
// text, so a placeholder can never collide with real content.
func codePlaceholder(index int) string {
	return "\x00" + strconv.Itoa(index) + "\x00"
}
