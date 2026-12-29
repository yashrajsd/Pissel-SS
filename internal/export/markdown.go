package export

import (
	"fmt"
	"strings"

	"github.com/yashrajsd/pissel/internal/document"
	"github.com/yashrajsd/pissel/pkg/models"
)

// MarkdownExporter renders a structured Document into consistent GitHub-Flavored Markdown.
type MarkdownExporter struct{}

func NewMarkdownExporter() *MarkdownExporter { return &MarkdownExporter{} }

var _ document.DocumentExporter = (*MarkdownExporter)(nil)

func (*MarkdownExporter) Format() string        { return "markdown" }
func (*MarkdownExporter) FileExtension() string { return ".md" }

// Export deterministically renders doc.Elements into Markdown without altering original data.
func (m *MarkdownExporter) Export(doc *models.Document) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("cannot export nil document")
	}
	var blocks []string
	for _, el := range doc.Elements {
		if el == nil {
			continue
		}
		rendered := renderElementMarkdown(el)
		if rendered != "" {
			blocks = append(blocks, rendered)
		}
	}
	if len(blocks) == 0 {
		return []byte(""), nil
	}
	return []byte(strings.Join(blocks, "\n\n") + "\n"), nil
}

func renderElementMarkdown(el *models.Element) string {
	switch el.Type {
	case models.ElementSection:
		var parts []string
		for _, ch := range el.Children {
			if ch == nil {
				continue
			}
			if r := renderElementMarkdown(ch); r != "" {
				parts = append(parts, r)
			}
		}
		return strings.Join(parts, "\n\n")

	case models.ElementHeading:
		level := el.GetMetaInt("level")
		if level < 1 {
			level = 2
		}
		if level > 6 {
			level = 6
		}
		return strings.Repeat("#", level) + " " + strings.TrimSpace(el.Text)

	case models.ElementParagraph:
		return strings.TrimSpace(el.Text)

	case models.ElementCode:
		lang := el.GetMetaString("language")
		fence := chooseCodeFence(el.Text)
		return fmt.Sprintf("%s%s\n%s\n%s", fence, lang, strings.TrimRight(el.Text, "\n"), fence)

	case models.ElementTerminal:
		lang := el.GetMetaString("language")
		if lang == "" {
			lang = "bash"
		}
		fence := chooseCodeFence(el.Text)
		return fmt.Sprintf("%s%s\n%s\n%s", fence, lang, strings.TrimRight(el.Text, "\n"), fence)

	case models.ElementList:
		return renderListMarkdown(el)

	case models.ElementTable:
		if el.Table != nil && len(el.Table.Rows) > 0 {
			return renderTableMarkdown(el.Table)
		}
		return strings.TrimSpace(el.Text)

	case models.ElementWarning:
		tag := "WARNING"
		if strings.EqualFold(el.GetMetaString("severity"), "error") {
			tag = "CAUTION"
		}
		lines := strings.Split(strings.TrimSpace(el.Text), "\n")
		out := make([]string, 0, len(lines)+1)
		out = append(out, "> [!"+tag+"]")
		for _, line := range lines {
			out = append(out, "> "+line)
		}
		return strings.Join(out, "\n")

	case models.ElementLink:
		u := strings.TrimSpace(el.Text)
		if u == "" {
			return ""
		}
		return fmt.Sprintf("[%s](%s)", u, u)

	default:
		return strings.TrimSpace(el.Text)
	}
}

func renderListMarkdown(el *models.Element) string {
	return renderListMarkdownIndented(el, 0)
}

func renderListMarkdownIndented(el *models.Element, depth int) string {
	ordered := false
	if v, ok := el.Metadata["ordered"].(bool); ok {
		ordered = v
	}
	if len(el.Children) == 0 {
		return strings.TrimSpace(el.Text)
	}
	indent := strings.Repeat("  ", depth)
	var lines []string
	itemNum := 0
	for _, ch := range el.Children {
		if ch == nil {
			continue
		}
		if ch.Type == models.ElementList {
			lines = append(lines, renderListMarkdownIndented(ch, depth+1))
			continue
		}
		itemNum++
		text := strings.TrimSpace(ch.Text)
		if ordered {
			lines = append(lines, fmt.Sprintf("%s%d. %s", indent, itemNum, text))
		} else {
			lines = append(lines, fmt.Sprintf("%s- %s", indent, text))
		}
		for _, sub := range ch.Children {
			if sub != nil && sub.Type == models.ElementList {
				lines = append(lines, renderListMarkdownIndented(sub, depth+1))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func renderTableMarkdown(t *models.TableData) string {
	if t == nil || len(t.Rows) == 0 || t.NumCols == 0 {
		return ""
	}
	var lines []string
	formatRow := func(row []models.TableCell) string {
		cells := make([]string, t.NumCols)
		for c := 0; c < t.NumCols; c++ {
			if c < len(row) {
				cells[c] = escapeMarkdownCell(row[c].Text)
			}
		}
		return "| " + strings.Join(cells, " | ") + " |"
	}

	if t.HasHeader {
		lines = append(lines, formatRow(t.Rows[0]))
		sep := make([]string, t.NumCols)
		for c := 0; c < t.NumCols; c++ {
			sep[c] = "---"
		}
		lines = append(lines, "| "+strings.Join(sep, " | ")+" |")
		for r := 1; r < len(t.Rows); r++ {
			lines = append(lines, formatRow(t.Rows[r]))
		}
	} else {
		// GFM requires a header row; emit an empty header row rather than inventing names.
		emptyHeader := make([]models.TableCell, t.NumCols)
		lines = append(lines, formatRow(emptyHeader))
		sep := make([]string, t.NumCols)
		for c := 0; c < t.NumCols; c++ {
			sep[c] = "---"
		}
		lines = append(lines, "| "+strings.Join(sep, " | ")+" |")
		for _, row := range t.Rows {
			lines = append(lines, formatRow(row))
		}
	}
	return strings.Join(lines, "\n")
}

func escapeMarkdownCell(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.TrimSpace(s)
}

func chooseCodeFence(text string) string {
	if strings.Contains(text, "```") {
		return "````"
	}
	return "```"
}
