package theme

import (
	"html/template"
	"strings"
)

// Tables in running text: a block whose lines all begin with "|" is a table, one row per line and its cells separated
// by "|" ("\|" is a "|" in a cell), as Markdown writes tables. A row of dashes below the first row (the line below the
// head, "|---|:-:|") makes that row the head of the table; one above the first row gives a table without a head the
// alignment of its columns. ":--" aligns a column to the left, ":-:" to the center, "--:" to the right, "---" as the
// theme has it. Equals signs instead of dashes in the first cell of that row ("|===|---|", ":==") make the first column
// the head of each row, as in a table of opening hours with the days down its side: screen readers name the head of
// its row and of its column with every cell (WCAG 2.1, 1.3.1). A line that begins with ": " above the first row is the
// caption of the table, which says what it holds. A cell, and the caption, hold a line of text with its marks and
// links (see inline), no line break. A paragraph that itself begins with "|" is protected with a backslash
// ("\| not a table").

// captionMark begins the line of the caption of a table, above its first row.
const captionMark = ": "

// isTable: are the lines those of a table, every one beginning with "|", the first perhaps its caption.
func isTable(lines []string) bool {
	if len(lines) > 1 && strings.HasPrefix(strings.TrimSpace(lines[0])+" ", captionMark) {
		lines = lines[1:]
	}
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			return false
		}
	}
	return len(lines) > 0
}

// tableBlock reads the lines of a table (see isTable): its caption, its rows with as many cells each as the widest
// one.
func tableBlock(lines []string) Block {
	block := Block{Kind: "table"}
	if first := strings.TrimSpace(lines[0]); !strings.HasPrefix(first, "|") {
		block.Caption = strings.TrimSpace(strings.TrimPrefix(first, ":"))
		lines = lines[1:]
	}
	for i, line := range lines {
		cells := splitRow(strings.TrimSpace(line))
		if separatorRow(cells) {
			if i <= 1 && block.Align == nil { // below the head, or above a table without one
				block.Head = i == 1
				block.Side = strings.Contains(cells[0], "=")
				block.Align = alignments(cells)
			}
			continue
		}
		block.Rows = append(block.Rows, cells)
	}
	width := len(block.Align)
	for _, row := range block.Rows {
		width = max(width, len(row))
	}
	for i := range block.Rows {
		for len(block.Rows[i]) < width {
			block.Rows[i] = append(block.Rows[i], "")
		}
	}
	for len(block.Align) < width {
		block.Align = append(block.Align, "")
	}
	return block
}

// splitRow: the cells of a row, each trimmed; the "|" at its start and its end are left out, "\|" is a "|" in a cell.
func splitRow(line string) []string {
	line = strings.TrimSuffix(strings.TrimPrefix(line, "|"), "|")
	if strings.HasSuffix(line, `\`) { // "a | b \|" ended with an escaped "|", which belongs to the cell
		line += "|"
	}
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cell.WriteByte('|')
			i++
		case line[i] == '|':
			cells = append(cells, strings.TrimSpace(cell.String()))
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}
	return append(cells, strings.TrimSpace(cell.String()))
}

// separatorRow: a row of cells of dashes and colons only (the line below the head of a Markdown table), its first
// cell perhaps of equals signs (the first column heads the rows).
func separatorRow(cells []string) bool {
	for i, cell := range cells {
		marks := "-"
		if i == 0 {
			marks = "-="
		}
		if strings.Trim(cell, marks+":") != "" || !strings.ContainsAny(cell, marks) {
			return false
		}
	}
	return true
}

// alignments: how the cells of a row of dashes align their columns: "left", "center", "right" or "".
func alignments(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		left, right := strings.HasPrefix(cell, ":"), strings.HasSuffix(cell, ":")
		switch {
		case left && right:
			out[i] = "center"
		case right:
			out[i] = "right"
		case left:
			out[i] = "left"
		}
	}
	return out
}

// table BLOCK writes a table of running text (see blocks) as HTML: <table> in <div class="text-table"> (which scrolls
// sideways where the table is wider than the text), its caption in <caption>, its head in <thead> with
// <th scope="col">, the first cell of every other row a <th scope="row"> where the first column heads the rows, the
// alignment of a column on each of its cells, the text of every cell with its marks (see inline).
// table TEXT reads the rows of a table written as text, its cells trimmed, without a row of dashes and without blank
// lines: the element "table" of the extension docs writes its rows itself.
func table(value any) any {
	if block, ok := value.(Block); ok {
		return tableHTML(block)
	}
	text, _ := value.(string)
	var out [][]string
	for _, line := range lines(text) {
		if cells := splitRow(line); !separatorRow(cells) {
			out = append(out, cells)
		}
	}
	if out == nil {
		return nil // no rows: an untyped nil, as a template tests it
	}
	return out
}

func tableHTML(block Block) template.HTML {
	if len(block.Rows) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString(`<div class="text-table"><table>`)
	if block.Caption != "" {
		out.WriteString("<caption>" + string(inline(block.Caption)) + "</caption>")
	}
	rows := block.Rows
	if block.Head {
		out.WriteString("<thead>")
		writeRow(&out, rows[0], block.Align, "col")
		out.WriteString("</thead>")
		rows = rows[1:]
	}
	if len(rows) > 0 {
		out.WriteString("<tbody>")
		for _, row := range rows {
			scope := ""
			if block.Side {
				scope = "row"
			}
			writeRow(&out, row, block.Align, scope)
		}
		out.WriteString("</tbody>")
	}
	out.WriteString("</table></div>")
	return template.HTML(out.String()) //nolint:gosec // G203: texts escaped by inline, the alignments fixed words
}

// writeRow writes a row of a table: every cell a <th scope="col"> in the head (scope "col"), the first one a
// <th scope="row"> in a row the first column heads (scope "row"), <td> else.
func writeRow(out *strings.Builder, cells, align []string, scope string) {
	out.WriteString("<tr>")
	for i, cell := range cells {
		tag := "td"
		if scope == "col" || (scope == "row" && i == 0) {
			tag = "th"
		}
		out.WriteString("<" + tag)
		if tag == "th" {
			out.WriteString(` scope="` + scope + `"`)
		}
		if i < len(align) && align[i] != "" {
			out.WriteString(` style="text-align:` + align[i] + `"`)
		}
		out.WriteString(">" + string(inline(cell)) + "</" + tag + ">")
	}
	out.WriteString("</tr>")
}
