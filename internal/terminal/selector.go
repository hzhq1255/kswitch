package terminal

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/rivo/tview"
)

var errSelectorUnavailable = errors.New("terminal selection is unavailable")

const selectorListLimit = 10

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
		rows: rows, labels: a.choiceLabels(rows),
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

// 提示、候选和当前项详情连在一起，列表不占满屏幕。
type selectorView struct {
	*tview.Box
	search                   *tview.InputField
	lang                     language
	title                    string
	rows                     []directory.Item
	labels                   []string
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
	words := strings.Fields(query)
	v.visible = v.visible[:0]
	for i, item := range v.rows {
		// ID 用于返回原条目，不显示也不参与搜索。
		searchable := item.Entry
		searchable.ID = ""
		if searchable.Matches(words) {
			v.visible = append(v.visible, i)
		}
	}
	v.current, v.first = 0, 0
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
	line := func(text string) {
		printSelectorLine(screen, text, x, y, width)
		y++
	}
	muted := func(text string) string { return "[::d]" + tview.Escape(text) }
	if v.searching {
		_, labelWidth := tview.Print(screen, tr("Search: "), x, y, width, tview.AlignLeft, tcell.ColorDefault)
		hint := tr("Enter Select  Esc Cancel")
		hintWidth := cellWidth(hint) + 2
		fieldWidth := width - labelWidth
		// 输入区不随文字长短抖动，给全宽字和光标留出空间。
		if fieldWidth-hintWidth >= 20 {
			fieldWidth -= hintWidth
			tview.Print(screen, muted(hint), x+labelWidth+fieldWidth+2, y, hintWidth-2, tview.AlignLeft, tcell.ColorDefault)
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
		line(muted(hint))
		if v.help && height >= 5 {
			line(muted(tr("/ Search  PgUp/PgDn Page  Home/End First/Last  Ctrl-C Cancel")))
			height--
		}
	}
	line("[aqua::b]?[-::-] [::b]" + tview.Escape(v.title) + "[-::-]")
	if len(v.visible) == 0 {
		line(muted(tr("No matching contexts")))
		return
	}

	// 矮窗口也留一点位置给详情，候选列表在通常的终端高度最多显示十行。
	bodyHeight := max(0, height-2)
	v.pageSize = min(selectorListLimit, max(1, bodyHeight-min(5, bodyHeight/2)))
	v.first = max(v.current-v.pageSize+1, min(v.current, v.first))
	v.first = min(v.first, max(0, len(v.visible)-v.pageSize))
	end := min(len(v.visible), v.first+v.pageSize)
	for i := v.first; i < end && bodyHeight > 0; i++ {
		offset := " "
		if i == v.first && v.first > 0 {
			offset = "↑"
		} else if i == end-1 && end < len(v.visible) {
			offset = "↓"
		}
		marker, nameStyle, detailStyle := " ", "[aqua::d]", "[silver::d]"
		if i == v.current {
			marker, nameStyle, detailStyle = "[lime::b]›[-::-]", "[red::b]", "[aqua]"
		}
		row := v.visible[i]
		name := display(v.rows[row].Name)
		label := muted(offset) + "[-::-] " + marker + "  " + nameStyle + tview.Escape(name) + "[-::-]"
		used := printSelectorLine(screen, label, x, y, width)
		if detail, ok := strings.CutPrefix(v.labels[row], name+" | "); ok && width-used > 3 {
			printSelectorLine(screen, "  "+detailStyle+"│ "+tview.Escape(detail), x+used, y, width-used)
		}
		y++
		bodyHeight--
	}
	if bodyHeight == 0 {
		return
	}
	item := v.rows[v.visible[v.current]]
	line("[lime::b]" + tr("Select: ") + tview.Escape(display(item.Name)) + "[-::-]")
	bodyHeight--
	if bodyHeight == 0 {
		return
	}
	line(muted("── " + tr("Context details") + " ──"))
	bodyHeight--
	fields := [][2]string{
		{tr("API Server"), item.Server}, {tr("Group"), item.Group},
		{tr("Tags"), strings.Join(item.Tags, ", ")}, {tr("Context"), item.Context},
		{tr("User"), item.User}, {tr("Namespace"), item.Namespace},
	}
	column := 0
	for _, field := range fields {
		if strings.TrimSpace(field[1]) != "" {
			column = max(column, tview.TaggedStringWidth(field[0])+3)
		}
	}
	for _, field := range fields {
		if bodyHeight == 0 {
			break
		}
		if strings.TrimSpace(field[1]) != "" {
			tview.Print(screen, muted(field[0]+":"), x, y, width, tview.AlignLeft, tcell.ColorDefault)
			printSelectorLine(screen, tview.Escape(display(field[1])), x+column, y, width-column)
			y++
			bodyHeight--
		}
	}
}

func printSelectorLine(screen tcell.Screen, text string, x, y, width int) int {
	if width <= 0 {
		return 0
	}
	if tview.TaggedStringWidth(text) > width {
		_, used := tview.Print(screen, text, x, y, width-1, tview.AlignLeft, tcell.ColorDefault)
		tview.Print(screen, "…", x+used, y, 1, tview.AlignLeft, tcell.ColorDefault)
		return used + 1
	}
	_, used := tview.Print(screen, text, x, y, width, tview.AlignLeft, tcell.ColorDefault)
	return used
}
