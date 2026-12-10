package terminal

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/rivo/tview"
)

// screen 为 nil 时，和环境选择器一样使用控制终端，不在 stdout 写交互内容。
func (a app) chooseNamespaceOnScreen(screen tcell.Screen, names []string, active string, refresh func(context.Context) (activation.NamespaceCandidates, error)) (string, error) {
	picker := tview.NewApplication().EnablePaste(true)
	if screen != nil {
		picker.SetScreen(screen)
	}
	search := tview.NewInputField().SetFieldStyle(tcell.StyleDefault)
	search.SetBackgroundColor(tcell.ColorDefault)
	view := &namespacePicker{
		Box: tview.NewBox(), search: search, lang: a.lang,
		names: names, active: active,
	}
	search.SetChangedFunc(view.filter)
	view.filter("")

	ctx, cancel := context.WithCancel(context.Background())
	var refreshClaimed atomic.Bool
	defer func() {
		// 终端异常退出时也不再接收尚未交付的刷新结果。
		refreshClaimed.Store(true)
		cancel()
	}()
	refreshFinished, closing := refresh == nil, false
	stop := func() {
		closing = true
		// QueueUpdateDraw 会等待事件循环。若后台已着手排入更新，
		// 由该更新负责退出；否则直接退出，不必等待网络请求。
		stopNow := refreshFinished || refreshClaimed.CompareAndSwap(false, true)
		cancel()
		if stopNow {
			picker.Stop()
		}
	}
	var selected string
	started := false
	if refresh != nil {
		view.hint = a.lang.text("Loading namespaces from the server…")
	}
	picker.SetRoot(view, true).SetFocus(search).SetAfterDrawFunc(func(tcell.Screen) {
		if started {
			return
		}
		started = true
		if refresh == nil {
			return
		}
		go func() {
			candidates, err := refresh(ctx)
			if !refreshClaimed.CompareAndSwap(false, true) {
				return
			}
			picker.QueueUpdateDraw(func() {
				refreshFinished = true
				if closing {
					picker.Stop()
					return
				}
				if err != nil {
					view.hint = a.lang.text("Server namespaces unavailable; showing local candidates.")
					return
				}
				view.hint = a.namespaceHint(candidates)
				if candidates.Online {
					view.replaceNames(candidates.Names)
				}
			})
		}()
	}).SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if closing {
			return nil
		}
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
				selected = view.visible[view.current]
				stop()
			}
		case tcell.KeyEscape, tcell.KeyCtrlC:
			stop()
		default:
			return event
		}
		return nil
	})
	if err := picker.Run(); err != nil {
		if !started {
			return "", errSelectorUnavailable
		}
		return "", fmt.Errorf("terminal selection failed: %w", err)
	}
	if selected == "" {
		return "", errCancelled
	}
	return selected, nil
}

type namespacePicker struct {
	*tview.Box
	search                   *tview.InputField
	lang                     language
	names, visible           []string
	active, hint             string
	current, first, pageSize int
}

func (v *namespacePicker) HasFocus() bool { return v.search.HasFocus() }

func (v *namespacePicker) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return v.search.InputHandler()
}

func (v *namespacePicker) PasteHandler() func(string, func(tview.Primitive)) {
	return v.search.PasteHandler()
}

func (v *namespacePicker) filter(query string) {
	v.filterNames(query)
	v.current, v.first = 0, 0
}

func (v *namespacePicker) filterNames(query string) {
	query = strings.ToLower(strings.TrimSpace(query))
	v.visible = v.visible[:0]
	for _, name := range v.names {
		if strings.Contains(strings.ToLower(name), query) {
			v.visible = append(v.visible, name)
		}
	}
}

func (v *namespacePicker) replaceNames(names []string) {
	selected := ""
	if len(v.visible) > 0 {
		selected = v.visible[v.current]
	}
	v.names = names
	v.filterNames(v.search.GetText())
	if index := slices.Index(v.visible, selected); index >= 0 {
		v.current = index
	} else {
		v.move(0)
	}
}

func (v *namespacePicker) move(delta int) {
	v.current = min(max(0, v.current+delta), max(0, len(v.visible)-1))
}

func (v *namespacePicker) Draw(screen tcell.Screen) {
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
	if v.search.GetText() == "" {
		screen.HideCursor()
		hint := tr("↑↓ Move  Type to filter  Enter Select  Esc Cancel")
		if cellWidth(hint) > width {
			hint = tr("↑↓  Type to filter  Enter Select  Esc Cancel")
		}
		if cellWidth(hint) > width {
			hint = "↑↓  " + tr("Enter Select  Esc Cancel")
		}
		line(selectorMuted(hint))
	} else {
		_, labelWidth := tview.Print(screen, tr("Search: "), x, y, width, tview.AlignLeft, tcell.ColorDefault)
		hint := tr("Enter Select  Esc Cancel")
		hintWidth := cellWidth(hint) + 2
		fieldWidth := width - labelWidth
		if fieldWidth-hintWidth >= 20 {
			fieldWidth -= hintWidth
			printSelectorLine(screen, selectorMuted(hint), x+labelWidth+fieldWidth+2, y, hintWidth-2)
		}
		if fieldWidth > 0 {
			v.search.SetRect(x+labelWidth, y, fieldWidth, 1)
			v.search.Draw(screen)
		}
		y++
	}
	if y < bottom {
		tview.Print(screen, "[::b]?", x, y, 1, tview.AlignLeft, tuiAccent)
		if width > 2 {
			printSelectorLine(screen, "[::b]"+tview.Escape(tr("Choose a namespace")), x+2, y, width-2)
		}
		y++
	}
	// 极矮窗口优先留下候选或无结果提示，不让离线说明占满列表。
	if v.hint != "" && bottom-y >= 2 {
		line(selectorMuted(v.hint))
	}
	if len(v.visible) == 0 {
		line(selectorMuted(tr("No matching namespaces")))
		return
	}

	v.pageSize = max(1, bottom-y-selectorBottomPadding)
	v.first = max(v.current-v.pageSize+1, min(v.current, v.first))
	v.first = min(v.first, max(0, len(v.visible)-v.pageSize))
	end := min(len(v.visible), v.first+v.pageSize)
	const nameX = selectorMarkerX + 1 + selectorColumnGap
	for row := v.first; row < end && y < bottom; row, y = row+1, y+1 {
		if row == v.first && v.first > 0 {
			printSelectorCell(screen, "↑", "[::d]", x, y, 1)
		} else if row == end-1 && end < len(v.visible) {
			printSelectorCell(screen, "↓", "[::d]", x, y, 1)
		}
		nameStyle, markStyle := "", "[::d]"
		if row == v.current {
			if width > 2 {
				printSelectorCell(screen, "›", "[lime::b]", x+2, y, 1)
			}
			nameStyle, markStyle = "[red::b]", "[aqua::b]"
		}
		name := v.visible[row]
		if width > selectorMarkerX {
			printSelectorCell(screen, currentMark(name, v.active), markStyle, x+selectorMarkerX, y, 1)
		}
		printSelectorCell(screen, display(name), nameStyle, x+nameX, y, width-nameX)
	}
}
