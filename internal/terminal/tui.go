package terminal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/commands/directory"
	"github.com/rivo/tview"
	"golang.org/x/term"
)

var tuiAccent = tcell.ColorLightSkyBlue
var tuiSelection = tcell.StyleDefault.Foreground(tcell.ColorBlack).Background(tuiAccent)

const tuiKeys = " Tab Focus  ↑↓ Move  Enter Details  / Search  a Import  e Edit  u Switch  p Probe  d Delete  ? Help"

type terminalUI struct {
	backend                       app
	screen                        *tview.Application
	pages                         *tview.Pages
	sidebar                       *tview.List
	table                         *tview.Table
	header, filter, details, keys *tview.TextView
	rows, visible                 []directory.Item
	query, group, probeStatus     string
	globalID                      string
	pendingFocus                  string
	busy, compact                 bool
	cancelBusy                    context.CancelFunc
	dialogKey                     func(*tcell.EventKey) *tcell.EventKey
}

func (a app) tui() error {
	output, ok := a.out.(*os.File)
	if !a.terminal || !ok || !term.IsTerminal(int(output.Fd())) {
		return errors.New(a.lang.text("tui requires an interactive terminal"))
	}
	ui, err := newTerminalUI(a)
	if err != nil {
		return err
	}
	return ui.screen.Run()
}

func newTerminalUI(a app) (*terminalUI, error) {
	u := &terminalUI{backend: a, screen: tview.NewApplication().EnablePaste(true), pages: tview.NewPages()}
	u.header = tview.NewTextView().SetTextColor(tuiAccent).SetWrap(false)
	u.filter = tview.NewTextView().SetWrap(false)
	u.keys = tview.NewTextView().SetTextColor(tuiAccent).SetWrap(false)
	u.renderKeys()

	u.sidebar = tview.NewList().ShowSecondaryText(false).SetHighlightFullLine(true).SetSelectedStyle(tuiSelection)
	u.sidebar.SetBorder(true).SetTitle(" " + u.backend.lang.text("Actions") + " ")
	for _, item := range []struct {
		title string
		key   rune
		run   func()
	}{
		{"Catalog", 'l', func() { u.screen.SetFocus(u.table) }},
		{"Import", 'a', u.importSources},
		{"Refresh source", 'R', u.refreshSource},
		{"Current context", 'c', u.currentContext},
		{"Backup", 'b', u.backup},
		{"Restore", 'r', u.restore},
		{"Help", '?', u.help},
		{"Quit", 'q', u.screen.Stop},
	} {
		u.sidebar.AddItem(u.backend.lang.text(item.title), "", item.key, item.run)
	}

	u.table = tview.NewTable().SetFixed(1, 0).SetSelectable(true, false).SetSelectedStyle(tuiSelection).
		SetBorders(true).SetBordersColor(tcell.ColorGray)
	u.table.SetBorder(true).SetTitle(" " + u.backend.lang.text("Contexts") + " ")
	u.table.SetSelectionChangedFunc(func(_, _ int) { u.renderDetails() })
	u.table.SetSelectedFunc(func(_, _ int) { u.inspect() })
	u.details = tview.NewTextView().SetScrollable(true).SetWrap(true).SetWordWrap(true)
	u.details.SetBorder(true).SetTitle(" "+u.backend.lang.text("Selected context")+" ").SetBorderPadding(0, 0, 1, 1)

	catalog := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(u.filter, 1, 0, false).
		AddItem(u.table, 0, 1, true).
		AddItem(u.details, 8, 0, false)
	body := tview.NewFlex().AddItem(u.sidebar, 23, 0, false).AddItem(catalog, 0, 1, true)
	root := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(u.header, 1, 0, false).AddItem(body, 0, 1, true).AddItem(u.keys, 1, 0, false)
	u.pages.AddPage("catalog", root, true, true)
	u.screen.SetRoot(u.pages, true).SetFocus(u.table).SetInputCapture(u.key)
	u.screen.SetBeforeDrawFunc(func(s tcell.Screen) bool {
		width, height := s.Size()
		compact := width < 72
		if compact != u.compact {
			u.compact = compact
			if compact {
				body.ResizeItem(u.sidebar, 0, 0)
			} else {
				body.ResizeItem(u.sidebar, 23, 0)
			}
			u.renderRows()
			if !u.busy {
				u.renderKeys()
			}
		}
		detailHeight := 8
		if height < 22 {
			detailHeight = 5
		}
		catalog.ResizeItem(u.details, detailHeight, 0)
		u.sidebar.SetBorderColor(tuiBorder(u.sidebar.HasFocus()))
		u.table.SetBorderColor(tuiBorder(u.table.HasFocus()))
		return false
	})
	return u, u.reload()
}

func (u *terminalUI) renderKeys() {
	if u.compact {
		u.keys.SetText(u.backend.lang.text(" ↑↓ Move  Enter Details  / Search  a Import  ? Help"))
		return
	}
	u.keys.SetText(u.backend.lang.text(tuiKeys))
}

func tuiBorder(focused bool) tcell.Color {
	if focused {
		return tuiAccent
	}
	return tcell.ColorGray
}

func (u *terminalUI) reload() error {
	rows, err := u.backend.directory.Catalog()
	if err != nil {
		return err
	}
	u.rows = rows
	u.globalID = u.backend.environment.DefaultID()
	label := u.backend.lang.text("unmanaged or unset")
	for _, item := range rows {
		if u.globalID == item.ID {
			label = item.Name
			break
		}
	}
	u.header.SetText(fmt.Sprintf(u.backend.lang.text(" KubeNav  /  Context library     Global default: %s"), display(label)))
	u.renderRows()
	return nil
}

func (u *terminalUI) selected() (directory.Item, bool) {
	index, _ := u.table.GetSelection()
	if index < 1 || index > len(u.visible) {
		return directory.Item{}, false
	}
	return u.visible[index-1], true
}

func (u *terminalUI) renderRows() {
	previous, _ := u.selected()
	u.visible = directory.Filter(u.rows, u.query, u.group, u.probeStatus)
	u.filter.SetText(fmt.Sprintf(u.backend.lang.text(" %d/%d contexts   Search: %s   Group: %s   Probe: %s"),
		len(u.visible), len(u.rows), display(orDash(u.query)), display(orDash(u.group)), orDash(u.backend.lang.text(u.probeStatus))))
	u.table.Clear().SetOffset(0, 0)
	labels := []string{"CURRENT", "Name", "Group", "Probe", "API Server"}
	widths := []int{cellWidth(u.backend.lang.text(labels[0])) + 2, 27, 14, 22, 48}
	expansions := []int{0, 2, 1, 1, 3}
	columns := len(labels)
	if u.compact {
		columns = 4
		widths[1], widths[2], widths[3] = 21, 11, 17
	}
	for col, label := range labels[:columns] {
		u.table.SetCell(0, col, tview.NewTableCell(" "+u.backend.lang.text(label)+" ").
			SetSelectable(false).SetTextColor(tuiAccent).SetAlign(tview.AlignCenter).SetMaxWidth(widths[col]))
	}
	cursor := 0
	if len(u.visible) > 0 {
		cursor = 1
	}
	for i, item := range u.visible {
		values := []string{currentMark(item.ID, u.globalID), item.Name, orDash(item.Group), u.backend.lang.text(item.Status()), orDash(item.Server)}
		for col, value := range values[:columns] {
			cell := tview.NewTableCell(" " + tview.Escape(display(value)) + " ").SetAlign(tview.AlignCenter).SetMaxWidth(widths[col])
			cell.SetExpansion(expansions[col])
			u.table.SetCell(i+1, col, cell)
		}
		if item.ID == previous.ID {
			cursor = i + 1
		}
	}
	// 刚导入或刷新的条目优先成为当前行，让用户立即看到结果。
	if focus := u.pendingFocus; focus != "" {
		u.pendingFocus = ""
		if index := slices.IndexFunc(u.visible, func(item directory.Item) bool { return item.ID == focus }); index >= 0 {
			cursor = index + 1
		}
	}
	u.table.Select(cursor, 0)
	u.renderDetails()
}

func orDash(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

func (u *terminalUI) renderDetails() {
	item, ok := u.selected()
	if !ok {
		hint := "No contexts match. Press / to change your search or x to clear filters."
		if len(u.rows) == 0 {
			hint = "The library is empty. Press a or choose Import to add kubeconfigs."
		}
		u.details.SetText(u.backend.lang.text(hint))
		return
	}
	u.details.SetText(contextSummary(u.backend.lang, item)).ScrollToBeginning()
}

func contextSummary(lang language, item directory.Item) string {
	return fmt.Sprintf(lang.text("%s  ·  ID %s\nContext: %s  ·  User: %s  ·  Namespace: %s\nAPI: %s\nVersion: %s  ·  Probe: %s\nGroup: %s  ·  Tags: %s"),
		display(item.Name), item.ID, display(item.Context), display(orDash(item.User)), display(orDash(item.Namespace)),
		display(orDash(item.Server)), display(orDash(item.Probe.Version)), lang.text(item.Status()),
		display(orDash(item.Group)), display(orDash(strings.Join(item.Tags, ", "))))
}

func (u *terminalUI) key(event *tcell.EventKey) *tcell.EventKey {
	if u.dialogKey != nil {
		if event.Key() == tcell.KeyCtrlC {
			event = tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
		}
		return u.dialogKey(event)
	}
	if u.busy {
		if u.cancelBusy != nil && (event.Key() == tcell.KeyEscape || event.Key() == tcell.KeyCtrlC) {
			u.cancelBusy()
		}
		return nil
	}
	switch event.Key() {
	case tcell.KeyTab, tcell.KeyBacktab:
		switch {
		case u.sidebar.HasFocus():
			u.screen.SetFocus(u.table)
		case !u.compact:
			u.screen.SetFocus(u.sidebar)
		}
		return nil
	case tcell.KeyLeft:
		if !u.compact {
			u.screen.SetFocus(u.sidebar)
		}
		return nil
	case tcell.KeyRight:
		u.screen.SetFocus(u.table)
		return nil
	case tcell.KeyEscape, tcell.KeyCtrlC:
		u.screen.Stop()
		return nil
	case tcell.KeyRune:
		switch event.Rune() {
		case 'q':
			u.screen.Stop()
		case '?':
			u.help()
		case '/':
			u.setFilter("Search names, groups and tags", &u.query)
		case 'g':
			u.setFilter("Filter by exact group", &u.group)
		case 's':
			u.selectProbeStatus()
		case 'x':
			u.query, u.group, u.probeStatus = "", "", ""
			u.renderRows()
		case 'a':
			u.importSources()
		case 'R':
			u.refreshSource()
		case 'c':
			u.currentContext()
		case 'b':
			u.backup()
		case 'r':
			u.restore()
		case 'e':
			u.entryAction("Edit", app.editItem)
		case 'u':
			u.entryAction("Global switch", func(a app, item directory.Item) error { return a.switchDefault(item.ID) })
		case 'p':
			u.entryAction("Probe", func(a app, item directory.Item) error {
				return u.cancellable("Probe", func(ctx context.Context) error {
					return a.probeItem(ctx, item, defaultProbeTimeout)
				})
			})
		case 'P':
			u.run("Probe all contexts", func(a app) error {
				return u.cancellable("Probe all contexts", func(ctx context.Context) error {
					return a.probeAll(ctx, defaultProbeTimeout)
				})
			})
		case 'd':
			u.removeSelected()
		default:
			return event
		}
		return nil
	}
	return event
}

func (u *terminalUI) setFilter(label string, value *string) {
	u.input(u.backend.lang.text(label)+u.backend.lang.text(" (empty clears the filter)"), *value, func(text string, err error) {
		if err == nil {
			*value = text
			u.renderRows()
		}
	})
}

func (u *terminalUI) selectProbeStatus() {
	statuses := append([]string{""}, probeStatusNames...)
	labels := []string{u.backend.lang.text("All probe statuses")}
	for _, status := range statuses[1:] {
		labels = append(labels, u.backend.lang.text(status))
	}
	u.pickDialog("Filter by exact probe status", labels, func(index int, err error) {
		if err == nil {
			u.probeStatus = statuses[index]
			u.renderRows()
		}
	})
}

func (u *terminalUI) inspect() {
	item, ok := u.selected()
	if !ok {
		return
	}
	var details strings.Builder
	fmt.Fprintln(&details, contextSummary(u.backend.lang, item))
	fmt.Fprintln(&details)
	u.backend.writeDetails(&details, item)
	u.message("Context details", details.String())
}

func (u *terminalUI) entryAction(title string, action func(app, directory.Item) error) {
	if item, ok := u.selected(); ok {
		u.run(title, func(a app) error {
			current, err := a.directory.Item(item.ID)
			if err != nil {
				return err
			}
			return action(a, current)
		})
	}
}

func (u *terminalUI) currentContext() {
	u.run("Current context", func(a app) error { return a.current(currentDetails) })
}

func (u *terminalUI) backup() {
	u.run("Backup", func(a app) error {
		path, err := a.console.ask(a.lang.text("Backup output path"))
		if err != nil || path == "" {
			return cancelledIfEmpty(err)
		}
		return a.backup(path)
	})
}

func cancelledIfEmpty(err error) error {
	if err == nil {
		return errCancelled
	}
	return err
}

const tuiHelp = `Tab or ←/→  Move focus between actions and catalog
↑/↓, PgUp/PgDn  Move or scroll
Enter  Open details or activate the selected action
/  Search       g  Filter group       s  Filter probe status       x  Clear filters
a  Import       R  Refresh source     c  Current context
e  Edit         u  Switch global      d  Delete
p  Probe        P  Probe all          b  Backup                   r  Restore
?  Help         q  Quit              Esc  Close or cancel a dialog

The * marker shows the global default. Use kubenav -e from zsh to switch only that shell.`

func (u *terminalUI) help() {
	u.message("Keyboard shortcuts", u.backend.lang.text(tuiHelp))
}
