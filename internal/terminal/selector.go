package terminal

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/rivo/tview"
	"github.com/rivo/uniseg"
)

var errSelectorUnavailable = errors.New("terminal selection is unavailable")

const (
	selectorListLimit       = 10
	selectorMediumThreshold = 110
	selectorWideThreshold   = 140
	selectorBottomPadding   = 1
	selectorHeaderStyle     = "[::bd]"
)

// screen 为 nil 时，tcell 在 macOS 和 Linux 上使用控制终端 /dev/tty，
// 不接触用于返回会话路径的 stdout；测试可以传入模拟屏幕。
func (a app) chooseOnScreen(screen tcell.Screen, rows []directory.Item, title string) (directory.Item, error) {
	selector := tview.NewApplication().EnablePaste(true)
	if screen != nil {
		selector.SetScreen(screen)
	}
	search := tview.NewInputField().SetFieldStyle(tcell.StyleDefault)
	search.SetBackgroundColor(tcell.ColorDefault)
	view := &selectorView{
		Box: tview.NewBox(), search: search, lang: a.lang, title: a.lang.text(title),
		rows: rows, defaultID: a.environment.DefaultID(),
	}
	search.SetChangedFunc(view.filter)
	view.filter("")

	var selected directory.Item
	confirmed, started := false, false
	selector.SetRoot(view, true).SetFocus(search).SetBeforeDrawFunc(func(tcell.Screen) bool {
		started = true
		return false
	}).SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyUp:
			view.move(-1)
		case tcell.KeyDown:
			view.move(1)
		case tcell.KeyPgUp:
			view.move(-view.pageSize)
		case tcell.KeyPgDn:
			view.move(view.pageSize)
		case tcell.KeyEnter:
			if len(view.visible) > 0 {
				selected = rows[view.visible[view.current]]
				confirmed = true
				selector.Stop()
			}
		case tcell.KeyEscape, tcell.KeyCtrlC:
			selector.Stop()
		case tcell.KeyHome, tcell.KeyEnd:
			if view.searching {
				return event
			}
			if event.Key() == tcell.KeyHome {
				view.move(-len(view.visible))
			} else {
				view.move(len(view.visible))
			}
		case tcell.KeyRune:
			if !view.searching && event.Modifiers() == tcell.ModNone {
				switch event.Rune() {
				case '?':
					view.help = !view.help
					return nil
				case '/':
					view.searching, view.help = true, false
					return nil
				}
			}
			return event
		default:
			return event
		}
		return nil
	})
	if err := selector.Run(); err != nil {
		if !started {
			// 例如 stdin 是 PTY 但进程没有控制终端；尚未开始接收按键，可以用编号菜单。
			return directory.Item{}, errSelectorUnavailable
		}
		return directory.Item{}, fmt.Errorf("terminal selection failed: %w", err)
	}
	if !confirmed {
		return directory.Item{}, errCancelled
	}
	return selected, nil
}

// 提示和标题始终在上方；窄屏在列表下方显示当前项详情。
type selectorView struct {
	*tview.Box
	search                   *tview.InputField
	lang                     language
	title                    string
	rows                     []directory.Item
	defaultID                string
	visible                  []int
	current, first, pageSize int
	searching, help          bool
}

func (v *selectorView) HasFocus() bool { return v.search.HasFocus() }

func (v *selectorView) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return v.search.InputHandler()
}

func (v *selectorView) PasteHandler() func(string, func(tview.Primitive)) {
	return v.search.PasteHandler()
}

func (v *selectorView) filter(query string) {
	if query != "" {
		v.searching, v.help = true, false
	}
	words := strings.Fields(strings.ToLower(query))
	v.visible = v.visible[:0]
	for i, item := range v.rows {
		if selectorMatches(item, words) {
			v.visible = append(v.visible, i)
		}
	}
	v.current, v.first = 0, 0
}

// selectorMatches 逐词匹配表格中可见的各列，忽略大小写；ID 只用于返回原条目。
func selectorMatches(item directory.Item, words []string) bool {
	fields := []string{
		item.Name, item.Group, strings.Join(item.Tags, " "),
		item.Server, item.Context, item.User, item.Namespace,
	}
	for _, word := range words {
		matched := false
		for _, field := range fields {
			if strings.Contains(strings.ToLower(field), word) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func (v *selectorView) move(delta int) {
	v.current = min(max(0, v.current+delta), max(0, len(v.visible)-1))
}

func (v *selectorView) Draw(screen tcell.Screen) {
	x, y, width, height := v.GetRect()
	if width <= 0 || height <= 0 {
		return
	}
	tr := v.lang.text
	bottom := y + height
	line := func(text string) {
		if y < bottom {
			printSelectorLine(screen, text, x, y, width)
			y++
		}
	}
	if v.searching {
		_, labelWidth := tview.Print(screen, tr("Search: "), x, y, width, tview.AlignLeft, tcell.ColorDefault)
		hint := tr("Enter Select  Esc Cancel")
		hintWidth := cellWidth(hint) + 2
		fieldWidth := width - labelWidth
		// 输入区不随文字长短抖动，给全宽字和光标留出空间。
		if fieldWidth-hintWidth >= 20 {
			fieldWidth -= hintWidth
			tview.Print(screen, selectorMuted(hint), x+labelWidth+fieldWidth+2, y, hintWidth-2, tview.AlignLeft, tcell.ColorDefault)
		}
		v.search.SetRect(x+labelWidth, y, fieldWidth, 1)
		v.search.Draw(screen)
		y++
	} else {
		screen.HideCursor()
		hint := tr("↑↓ Move  Type to filter  Enter Select  Esc Cancel  ? Help")
		if tview.TaggedStringWidth(hint) > width {
			hint = tr("↑↓  Type to filter  Enter Select  Esc Cancel")
		}
		if tview.TaggedStringWidth(hint) > width {
			hint = tr("↑↓  Enter Select  Esc Cancel  ? Help")
		}
		line(selectorMuted(hint))
		if v.help && height >= 5 {
			line(selectorMuted(tr("/ Search  PgUp/PgDn Page  Home/End First/Last  Ctrl-C Cancel")))
		}
	}
	line("[aqua::b]?[-::-] [::b]" + tview.Escape(v.title) + "[-::-]")
	bodyHeight := bottom - y
	v.pageSize = 1
	if bodyHeight == 0 {
		return
	}
	// 窗口极矮时，优先留下可选条目或无结果提示。
	header := bodyHeight >= 2
	if header {
		bodyHeight--
	}
	table := width >= selectorMediumThreshold
	if table {
		bodyHeight = max(1, bodyHeight-selectorBottomPadding)
		v.pageSize = bodyHeight
	} else {
		// 窄窗口在列表下方给详情留空间，并保留原来的分页上限。
		v.pageSize = min(selectorListLimit, max(1, bodyHeight-min(5, bodyHeight/2)))
	}
	v.first = max(v.current-v.pageSize+1, min(v.current, v.first))
	v.first = min(v.first, max(0, len(v.visible)-v.pageSize))
	end := min(len(v.visible), v.first+v.pageSize)
	if table {
		v.drawTable(screen, x, y, width, end, header)
	} else {
		nameWidth := v.drawCompactList(screen, x, y, width, end, header)
		if len(v.visible) != 0 {
			listHeight := end - v.first
			v.drawDetails(screen, x, bottom-bodyHeight+listHeight, width, bodyHeight-listHeight, nameWidth)
		}
	}
	if len(v.visible) == 0 {
		if header {
			y++
		}
		line(selectorMuted(tr("No matching contexts")))
	}
}

type selectorColumn struct {
	label        string
	width, share int
	value        func(directory.Item) string
}

func selectorColumns(width int, lang language) []selectorColumn {
	columns := []selectorColumn{
		{"Name", 20, 3, func(item directory.Item) string { return item.Name }},
		{"Group", 11, 1, func(item directory.Item) string { return item.Group }},
	}
	if width >= selectorWideThreshold {
		columns = append(columns, selectorColumn{"Tags", 12, 1, func(item directory.Item) string { return strings.Join(item.Tags, ", ") }})
	}
	columns = append(columns,
		selectorColumn{"API Server", 32, 5, func(item directory.Item) string { return item.Server }},
		selectorColumn{"Context", 17, 3, func(item directory.Item) string { return item.Context }},
	)
	if width >= selectorWideThreshold {
		columns = append(columns,
			selectorColumn{"User ref", 14, 2, func(item directory.Item) string { return item.User }},
			selectorColumn{"Namespace", 13, 2, func(item directory.Item) string { return item.Namespace }},
		)
	}
	remaining, shares := width-selectorMarkerX-1-selectorColumnGap*len(columns), 0
	for i := range columns {
		col := &columns[i]
		col.label = lang.text(col.label)
		col.width = max(col.width, cellWidth(col.label))
		remaining -= col.width
		shares += col.share
	}
	// 按权重分配余量，优先给地址、名称和上下文；累积计算不丢弃零散字格。
	allocated, cumulative := 0, 0
	for i := range columns {
		cumulative += columns[i].share
		next := remaining * cumulative / shares
		columns[i].width += next - allocated
		allocated = next
	}
	return columns
}

const (
	selectorMarkerX   = 4
	selectorColumnGap = 2
)

func (v *selectorView) drawTable(screen tcell.Screen, x, y, width, end int, header bool) {
	columns := selectorColumns(width, v.lang)
	start := x + selectorMarkerX + 1 + selectorColumnGap
	if header {
		printSelectorCell(screen, "*", selectorHeaderStyle, x+selectorMarkerX, y, 1)
		columnX := start
		for _, col := range columns {
			printSelectorCell(screen, col.label, selectorHeaderStyle, columnX, y, col.width)
			columnX += col.width + selectorColumnGap
		}
		y++
	}
	for i := v.first; i < end; i++ {
		nameStyle, detailStyle := v.drawGutter(screen, x, y, width, i, end)
		item := v.rows[v.visible[i]]
		printSelectorCell(screen, currentMark(item.ID, v.defaultID), detailStyle, x+selectorMarkerX, y, 1)
		columnX := start
		for j, col := range columns {
			style := detailStyle
			if j == 0 {
				style = nameStyle
			}
			printSelectorCell(screen, selectorValue(col.value(item)), style, columnX, y, col.width)
			columnX += col.width + selectorColumnGap
		}
		y++
	}
}

func (v *selectorView) drawCompactList(screen tcell.Screen, x, y, width, end int, header bool) int {
	const (
		nameStart = 5 // 翻页箭头、选中标记和留白
		nameGap   = 2 // 名称后到分隔符的留白
		detailGap = 2 // 分隔符和一个空格
	)
	nameLabel, serverLabel := v.lang.text("Name"), v.lang.text("API Server")
	available := max(0, width-nameStart)
	showServer := available >= cellWidth(nameLabel)+nameGap+detailGap+cellWidth(serverLabel)
	if showServer {
		available -= nameGap + detailGap + cellWidth(serverLabel)
	}
	nameWidth := cellWidth(nameLabel)
	for _, row := range v.visible[v.first:end] {
		nameWidth = max(nameWidth, cellWidth(display(v.rows[row].Name)))
	}
	nameWidth = min(nameWidth, available, 28)
	separator := nameStart + nameWidth + nameGap
	serverStart := separator + detailGap
	if header {
		printSelectorCell(screen, nameLabel, selectorHeaderStyle, x+nameStart, y, nameWidth)
		if showServer {
			printSelectorCell(screen, "│", "[::d]", x+separator, y, 1)
			printSelectorCell(screen, serverLabel, selectorHeaderStyle, x+serverStart, y, width-serverStart)
		}
		y++
	}

	for i := v.first; i < end; i++ {
		nameStyle, detailStyle := v.drawGutter(screen, x, y, width, i, end)
		item := v.rows[v.visible[i]]
		printSelectorCell(screen, selectorValue(item.Name), nameStyle, x+nameStart, y, nameWidth)
		if showServer {
			printSelectorCell(screen, "│", "[::d]", x+separator, y, 1)
			printSelectorCell(screen, selectorValue(item.Server), detailStyle, x+serverStart, y, width-serverStart)
		}
		y++
	}
	return nameWidth
}

func (v *selectorView) drawGutter(screen tcell.Screen, x, y, width, row, end int) (nameStyle, detailStyle string) {
	if row == v.first && v.first > 0 {
		printSelectorCell(screen, "↑", "[::d]", x, y, 1)
	} else if row == end-1 && end < len(v.visible) {
		printSelectorCell(screen, "↓", "[::d]", x, y, 1)
	}
	if row == v.current {
		if width > 2 {
			printSelectorCell(screen, "›", "[lime::b]", x+2, y, 1)
		}
		return "[red::b]", "[aqua::b]"
	}
	return "", "[::d]"
}

func selectorValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return display(value)
}

func (v *selectorView) drawDetails(screen tcell.Screen, x, y, width, height, nameWidth int) {
	if height == 0 {
		return
	}
	tr := v.lang.text
	item := v.rows[v.visible[v.current]]
	caption := tr("Context details")
	heading := "[::b]" + tview.Escape(caption)
	if fill := width - cellWidth(caption) - 2; fill >= 2 {
		heading = selectorMuted(strings.Repeat("─", fill/2)) + "[-::-][::b] " + tview.Escape(caption) + " [-::-]" +
			selectorMuted(strings.Repeat("─", fill-fill/2))
	}
	printSelectorLine(screen, heading, x, y, width)
	fields := [][2]string{
		{tr("API Server"), item.Server}, {tr("Group"), item.Group},
		{tr("Tags"), strings.Join(item.Tags, ", ")}, {tr("Context"), item.Context},
		{tr("User"), item.User}, {tr("Namespace"), item.Namespace},
	}
	if cellWidth(display(item.Name)) > nameWidth {
		fields = append([][2]string{{tr("Name"), item.Name}}, fields...)
	}
	column := 0
	for _, field := range fields {
		if strings.TrimSpace(field[1]) != "" {
			column = max(column, tview.TaggedStringWidth(field[0])+3)
		}
	}
	used := 1
	for _, field := range fields {
		if used == height {
			break
		}
		if strings.TrimSpace(field[1]) != "" {
			tview.Print(screen, selectorMuted(field[0]+":"), x, y+used, width, tview.AlignLeft, tcell.ColorDefault)
			printSelectorCell(screen, display(field[1]), "", x+column, y+used, width-column)
			used++
		}
	}
}

func selectorMuted(text string) string {
	return "[::d]" + tview.Escape(text)
}

// 省略号也使用本列样式，不拆开宽字符或组合字符。
func printSelectorCell(screen tcell.Screen, text, style string, x, y, width int) {
	if width <= 0 {
		return
	}
	if cellWidth(text) > width {
		graphemes := uniseg.NewGraphemes(text)
		end, remaining := 0, width-1
		for graphemes.Next() && graphemes.Width() <= remaining {
			remaining -= graphemes.Width()
			_, end = graphemes.Positions()
		}
		text = text[:end] + "…"
	}
	tview.Print(screen, style+tview.Escape(text), x, y, width, tview.AlignLeft, tcell.ColorDefault)
}

func printSelectorLine(screen tcell.Screen, text string, x, y, width int) {
	if tview.TaggedStringWidth(text) > width {
		_, used := tview.Print(screen, text, x, y, width-1, tview.AlignLeft, tcell.ColorDefault)
		tview.Print(screen, "…", x+used, y, 1, tview.AlignLeft, tcell.ColorDefault)
		return
	}
	tview.Print(screen, text, x, y, width, tview.AlignLeft, tcell.ColorDefault)
}
