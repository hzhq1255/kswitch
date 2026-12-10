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

func colorEnabled(out io.Writer) bool {
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled || os.Getenv("TERM") == "dumb" {
		return false
	}
	if tty, ok := out.(interface{ isTTY() bool }); ok {
		return tty.isTTY()
	}
	return isTerminal(out)
}

const (
	sgrReset  = "\x1b[0m"
	sgrBold   = "\x1b[1m"
	sgrDim    = "\x1b[2m"
	sgrRed    = "\x1b[31m"
	sgrGreen  = "\x1b[32m"
	sgrYellow = "\x1b[33m"
)

type boxCellStyle func(row, column int, value string) string

type boxCell struct {
	text, sgr string
}

// writeBoxTable 按终端字格而非字节居中，中文和英文使用同一套表格。
// 传入样式时也会加粗表头、淡化边框；转义序列只在写出时加入。
func writeBoxTable(out io.Writer, headings []string, rows [][]string, styles ...boxCellStyle) {
	var style boxCellStyle
	var headerSGR, borderSGR string
	if len(styles) > 0 && styles[0] != nil {
		style = styles[0]
		headerSGR, borderSGR = sgrBold, sgrDim
	}
	widths := make([]int, len(headings))
	header := make([]boxCell, len(headings))
	totalWidth := 1 + 3*len(headings)
	for i, heading := range headings {
		widths[i] = cellWidth(heading)
		header[i] = boxCell{heading, headerSGR}
	}
	body := make([][]boxCell, len(rows))
	for i, row := range rows {
		body[i] = make([]boxCell, len(row))
		for j, value := range row {
			widths[j] = max(widths[j], cellWidth(value))
			body[i][j].text = value
			if style != nil {
				body[i][j].sgr = style(i, j, value)
			}
		}
	}
	for _, width := range widths {
		totalWidth += width
	}
	if width := tableOutputWidth(out); width > 0 && totalWidth > width {
		writeCompactBoxTable(out, header, body, width, borderSGR)
		return
	}
	renderBoxTable(out, widths, [][]boxCell{header}, body, borderSGR)
}

// 窄屏逐条显示字段和值。优先保留完整 ID，过长的内容在格内折行而非裁掉。
func writeCompactBoxTable(out io.Writer, headings []boxCell, rows [][]boxCell, width int, borderSGR string) {
	var labelWidth, valueWidth int
	for _, heading := range headings {
		labelWidth = max(labelWidth, cellWidth(heading.text))
	}
	for _, row := range rows {
		for _, value := range row {
			valueWidth = max(valueWidth, cellWidth(value.text))
		}
	}
	available := max(4, width-7) // 两列的左右留白加三条竖线。
	labelWidth = min(labelWidth, max(2, min(available/3, available-min(valueWidth, 32))))
	valueWidth = max(2, min(valueWidth, available-labelWidth))
	widths := []int{labelWidth, valueWidth}
	wrap := func(label, value boxCell) [][]boxCell {
		left := tview.WordWrap(tview.Escape(label.text), labelWidth)
		right := tview.WordWrap(tview.Escape(value.text), valueWidth)
		lines := make([][]boxCell, max(len(left), len(right)))
		for i := range lines {
			lines[i] = make([]boxCell, 2)
			if i < len(left) {
				lines[i][0] = boxCell{tview.Unescape(left[i]), label.sgr}
			}
			if i < len(right) {
				lines[i][1] = boxCell{tview.Unescape(right[i]), value.sgr}
			}
		}
		return lines
	}
	if len(rows) == 0 {
		rows = [][]boxCell{make([]boxCell, len(headings))}
	}
	for i, row := range rows {
		if i > 0 {
			fmt.Fprintln(out)
		}
		var body [][]boxCell
		for j := 1; j < len(headings); j++ {
			body = append(body, wrap(headings[j], row[j])...)
		}
		renderBoxTable(out, widths, wrap(headings[0], row[0]), body, borderSGR)
	}
}

func renderBoxTable(out io.Writer, widths []int, header, rows [][]boxCell, borderSGR string) {
	var line strings.Builder
	endStyle := func(sgr string) {
		if sgr != "" {
			line.WriteString(sgrReset)
		}
	}
	vertical := func() {
		line.WriteString(borderSGR)
		line.WriteRune('│')
		endStyle(borderSGR)
	}
	border := func(left, fill, join, right string) {
		line.WriteString(borderSGR)
		line.WriteString(left)
		for i, width := range widths {
			if i > 0 {
				line.WriteString(join)
			}
			line.WriteString(strings.Repeat(fill, width+2))
		}
		line.WriteString(right)
		endStyle(borderSGR)
		fmt.Fprintln(out, line.String())
		line.Reset()
	}
	cells := func(row []boxCell) {
		vertical()
		for i, value := range row {
			padding := max(0, widths[i]-cellWidth(value.text))
			line.WriteString(value.sgr)
			line.WriteString(strings.Repeat(" ", 1+padding/2))
			line.WriteString(value.text)
			line.WriteString(strings.Repeat(" ", 1+padding-padding/2))
			endStyle(value.sgr)
			vertical()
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
