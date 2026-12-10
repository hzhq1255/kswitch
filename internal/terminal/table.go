package terminal

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/rivo/tview"
	"golang.org/x/term"
)

func cellWidth(value string) int {
	return tview.TaggedStringWidth(tview.Escape(value))
}

func currentMark(id, defaultID string) string {
	if id != "" && id == defaultID {
		return "*"
	}
	return ""
}

// 表格也会写入 TUI 弹窗的缓冲区，此时宽度由弹窗而非 stdout 决定。
type tableOutput struct {
	io.Writer
	width int
}

func tableOutputWidth(out io.Writer) int {
	switch out := out.(type) {
	case tableOutput:
		return out.width
	case *os.File:
		width, _, _ := term.GetSize(int(out.Fd()))
		return width
	default:
		return 0
	}
}

// writeBoxTable 按终端字格而非字节居中，中文和英文使用同一套表格。
func writeBoxTable(out io.Writer, headings []string, rows [][]string) {
	widths := make([]int, len(headings))
	totalWidth := 1 + 3*len(headings)
	for i, heading := range headings {
		widths[i] = cellWidth(heading)
	}
	for _, row := range rows {
		for i, value := range row {
			widths[i] = max(widths[i], cellWidth(value))
		}
	}
	for _, width := range widths {
		totalWidth += width
	}
	if width := tableOutputWidth(out); width > 0 && totalWidth > width {
		writeCompactBoxTable(out, headings, rows, width)
		return
	}
	renderBoxTable(out, widths, [][]string{headings}, rows)
}

// 窄屏逐条显示字段和值。优先保留完整 ID，过长的内容在格内折行而非裁掉。
func writeCompactBoxTable(out io.Writer, headings []string, rows [][]string, width int) {
	var labelWidth, valueWidth int
	for _, heading := range headings {
		labelWidth = max(labelWidth, cellWidth(heading))
	}
	for _, row := range rows {
		for _, value := range row {
			valueWidth = max(valueWidth, cellWidth(value))
		}
	}
	available := max(4, width-7) // 两列的左右留白加三条竖线。
	labelWidth = min(labelWidth, max(2, min(available/3, available-min(valueWidth, 32))))
	valueWidth = max(2, min(valueWidth, available-labelWidth))
	widths := []int{labelWidth, valueWidth}
	wrap := func(label, value string) [][]string {
		left := tview.WordWrap(tview.Escape(label), labelWidth)
		right := tview.WordWrap(tview.Escape(value), valueWidth)
		lines := make([][]string, max(len(left), len(right)))
		for i := range lines {
			lines[i] = make([]string, 2)
			if i < len(left) {
				lines[i][0] = tview.Unescape(left[i])
			}
			if i < len(right) {
				lines[i][1] = tview.Unescape(right[i])
			}
		}
		return lines
	}
	if len(rows) == 0 {
		rows = [][]string{make([]string, len(headings))}
	}
	for i, row := range rows {
		if i > 0 {
			fmt.Fprintln(out)
		}
		var body [][]string
		for j := 1; j < len(headings); j++ {
			body = append(body, wrap(headings[j], row[j])...)
		}
		renderBoxTable(out, widths, wrap(headings[0], row[0]), body)
	}
}

func renderBoxTable(out io.Writer, widths []int, header, rows [][]string) {
	var line strings.Builder
	border := func(left, fill, join, right string) {
		line.WriteString(left)
		for i, width := range widths {
			if i > 0 {
				line.WriteString(join)
			}
			line.WriteString(strings.Repeat(fill, width+2))
		}
		line.WriteString(right)
		fmt.Fprintln(out, line.String())
		line.Reset()
	}
	cells := func(row []string) {
		line.WriteRune('│')
		for i, value := range row {
			padding := max(0, widths[i]-cellWidth(value))
			line.WriteString(strings.Repeat(" ", 1+padding/2))
			line.WriteString(value)
			line.WriteString(strings.Repeat(" ", 1+padding-padding/2))
			line.WriteRune('│')
		}
		fmt.Fprintln(out, line.String())
		line.Reset()
	}

	border("┌", "─", "┬", "┐")
	for _, line := range header {
		cells(line)
	}
	if len(rows) > 0 {
		border("╞", "═", "╪", "╡")
		for _, row := range rows {
			cells(row)
		}
	}
	border("└", "─", "┴", "┘")
}
