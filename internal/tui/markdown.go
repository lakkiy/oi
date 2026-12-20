package tui

import (
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Interpret a small terminal-friendly subset. Input has already passed
// through plain, so only styles generated here can reach the terminal.
var inlineSyntax = regexp.MustCompile("\x60[^\x60]+\x60|\\*\\*[^*]+\\*\\*|\\[[^\\]]+\\]\\(https?://[^)]+\\)")

func inlineMarkdown(s string) string {
	return inlineSyntax.ReplaceAllStringFunc(s, func(part string) string {
		switch part[0] {
		case '*':
			return strong.Render(part[2 : len(part)-2])
		case '[':
			title, url, _ := strings.Cut(part[1:len(part)-1], "](")
			return hunk.Underline(true).Render(title) + " " + muted.Render(url)
		default:
			return hunk.Render(part[1 : len(part)-1])
		}
	})
}

func markdown(text string, width int) []string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	var rows []string
	// Defer block spacing until content follows. A Markdown blank line
	// and a block boundary then produce just one gap, even while streaming.
	gap := false
	begin := func(block bool) {
		if (gap || block) && len(rows) > 0 && rows[len(rows)-1] != "" {
			rows = append(rows, "")
		}
		gap = false
	}
	fence, lang := "", ""
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
				gap = true
				continue
			}
			if lang == "diff" || lang == "patch" {
				line = highlightDiff(line)
			} else if line != "" {
				line = amber.Render(line)
			}
			rows = append(rows, wrap(line, width)...)
			continue
		}
		if trimmed == "" {
			gap = true
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			begin(true)
			fence, lang = trimmed[:3], strings.TrimSpace(trimmed[3:])
			if lang != "" {
				rows = append(rows, muted.Render(ansi.Truncate(lang, width, "…")))
			}
			continue
		}
		if strings.Contains(line, "|") && i+1 < len(lines) && strings.Contains(lines[i+1], "|") {
			if table, n := renderTable(lines[i:], width); n > 0 {
				begin(true)
				rows = append(rows, table...)
				gap = true
				i += n - 1
				continue
			}
		}
		title := strings.TrimLeft(line, "#")
		heading := len(title) < len(line) && strings.HasPrefix(title, " ")
		begin(heading)
		switch {
		case heading:
			gap = true
			line = amber.Bold(true).Render(ansi.Strip(inlineMarkdown(strings.TrimSpace(title))))
		case strings.HasPrefix(line, "> "):
			line = comment.Render("│ " + line[2:])
		default:
			if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
				line = strings.Replace(line, trimmed, "• "+trimmed[2:], 1)
			}
			line = inlineMarkdown(line)
		}
		rows = append(rows, wrap(line, width)...)
	}
	return rows
}

func cells(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	if !strings.HasSuffix(s, "\\|") {
		s = strings.TrimSuffix(s, "|")
	}
	var parts []string
	var cell strings.Builder
	code := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '|':
			cell.WriteByte('|')
			i++
		case s[i] == '`':
			code = !code
			cell.WriteByte(s[i])
		case s[i] == '|' && !code:
			parts = append(parts, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(s[i])
		}
	}
	return append(parts, strings.TrimSpace(cell.String()))
}

func renderTable(lines []string, width int) ([]string, int) {
	header, sep := cells(lines[0]), cells(lines[1])
	if len(header) != len(sep) || len(header) > 64 {
		return nil, 0
	}
	for _, s := range sep {
		dash := strings.Trim(s, ":")
		if dash == "" || strings.Trim(dash, "-") != "" {
			return nil, 0
		}
	}
	data := [][]string{header}
	n := 2
	for n < len(lines) && strings.Contains(lines[n], "|") {
		row := cells(lines[n])
		if len(row) != len(header) {
			break
		}
		data = append(data, row)
		n++
	}
	sizes := make([]int, len(header))
	for _, row := range data {
		for j, cell := range row {
			row[j] = ansi.Strip(inlineMarkdown(cell))
			sizes[j] = max(sizes[j], 2, ansi.StringWidth(row[j]))
		}
	}
	// Reserve space for each column before giving remaining cells to wide
	// columns. Very narrow screens get one field per line.
	available := width - 3*(len(sizes)-1)
	// Retain the compact layout if the outer border would squeeze a
	// column below the width of one CJK character.
	boxed := available >= 2*len(sizes)+4
	if boxed {
		available -= 4
	}
	var out []string
	if available < 2*len(sizes) {
		for i, row := range data {
			for j, v := range row {
				if i == 0 && len(data) > 1 {
					continue
				}
				if i > 0 {
					v = header[j] + " · " + v
				}
				out = append(out, wrap(v, width)...)
			}
		}
		return out, n
	}
	// Allocate the shortest columns first so a single long description
	// can use the space left over by ID and number columns.
	order := make([]int, len(sizes))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return sizes[a] - sizes[b] })
	for i, col := range order {
		sizes[col] = min(sizes[col], available/(len(order)-i))
		available -= sizes[col]
	}
	dividers := make([]string, len(sizes))
	for j := range sizes {
		dividers[j] = strings.Repeat("─", sizes[j])
	}
	if boxed {
		out = append(out, rule.Render("┌─"+strings.Join(dividers, "─┬─")+"─┐"))
	}
	for i, row := range data {
		parts := make([][]string, len(row))
		height := 1
		for j, value := range row {
			parts[j] = wrap(value, sizes[j])
			height = max(height, len(parts[j]))
		}
		for k := 0; k < height; k++ {
			var fields []string
			for j, w := range sizes {
				cell := ""
				if k < len(parts[j]) {
					cell = parts[j][k]
				}
				gap := max(0, w-ansi.StringWidth(cell))
				left := 0
				if strings.HasSuffix(sep[j], ":") {
					left = gap
					if strings.HasPrefix(sep[j], ":") {
						left /= 2
					}
				}
				fields = append(fields, strings.Repeat(" ", left)+cell+strings.Repeat(" ", gap-left))
			}
			line := strings.Join(fields, " │ ")
			if i == 0 {
				line = strong.Render(line)
			}
			if boxed {
				line = rule.Render("│ ") + line + rule.Render(" │")
			}
			out = append(out, line)
		}
		if boxed && i < len(data)-1 {
			out = append(out, rule.Render("├─"+strings.Join(dividers, "─┼─")+"─┤"))
		} else if !boxed && i == 0 {
			out = append(out, rule.Render(strings.Join(dividers, "─┼─")))
		}
	}
	if boxed {
		out = append(out, rule.Render("└─"+strings.Join(dividers, "─┴─")+"─┘"))
	}
	return out, n
}
