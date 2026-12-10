package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/rivo/tview"
)

const dialogWidth = 86

// centeredDialog 每次重绘时都把弹窗限制在当前终端的尺寸内。
type centeredDialog struct {
	tview.Primitive
	width, height int
}

func (p centeredDialog) Draw(screen tcell.Screen) {
	x, y, width, height := p.GetRect()
	w, h := min(p.width, width), min(p.height, height)
	p.SetRect(x+(width-w)/2, y+(height-h)/2, w, h)
	p.Primitive.Draw(screen)
}

func (u *terminalUI) dialog(title string, content tview.Primitive, height int, key func(*tcell.EventKey) *tcell.EventKey) {
	frame := tview.NewFlex().AddItem(content, 0, 1, true)
	frame.SetBorder(true).SetTitle(" " + tview.Escape(display(u.backend.lang.text(title))) + " ").SetBorderColor(tuiAccent)
	frame.SetBorderPadding(0, 0, 1, 1)
	u.dialogKey = key
	u.pages.AddPage("dialog", centeredDialog{frame, dialogWidth, height}, true, true)
	u.screen.SetFocus(frame)
}

func (u *terminalUI) closeDialog() {
	u.dialogKey = nil
	u.pages.RemovePage("dialog")
	u.screen.SetFocus(u.table)
}

func (u *terminalUI) message(title, text string) {
	body := tview.NewTextView().SetScrollable(true).SetWrap(true).SetWordWrap(true).SetText(text)
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(body, 0, 1, true).
		AddItem(tview.NewTextView().SetTextColor(tuiAccent).SetText(u.backend.lang.text(" ↑↓ / PgUp PgDn Scroll    Enter / Esc Close")), 1, 0, false)
	u.dialog(title, layout, 18, func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape, tcell.KeyEnter:
			u.closeDialog()
			return nil
		}
		return event
	})
}

func (u *terminalUI) input(label, initial string, done func(string, error)) {
	field := tview.NewInputField().SetFieldWidth(0).SetText(initial).SetLabel("> ")
	field.SetFieldBackgroundColor(tcell.ColorDarkSlateGray)
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewTextView().SetText(label).SetWrap(true), 2, 0, false).
		AddItem(field, 1, 0, true).
		AddItem(tview.NewTextView().SetTextColor(tuiAccent).SetText(u.backend.lang.text(" Enter Continue    Esc Cancel")), 1, 0, false)
	u.dialog("Input", layout, 7, func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape:
			u.closeDialog()
			done("", errCancelled)
			return nil
		case tcell.KeyEnter:
			u.closeDialog()
			done(strings.TrimSpace(field.GetText()), nil)
			return nil
		}
		return event
	})
}

func (u *terminalUI) confirmDialog(title, text, question string, done func(bool, error)) {
	body := tview.NewTextView().SetScrollable(true).SetWrap(true).SetWordWrap(true).SetText(text)
	choices := tview.NewList().ShowSecondaryText(false).SetSelectedStyle(tuiSelection)
	finish := func(accepted bool) {
		u.closeDialog()
		done(accepted, nil)
	}
	choices.AddItem(u.backend.lang.text("Cancel"), "", 'n', func() { finish(false) })
	choices.AddItem(strings.TrimRight(question, "?？"), "", 'y', func() { finish(true) })
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(body, 0, 1, false).
		AddItem(choices, 2, 0, true).
		AddItem(tview.NewTextView().SetTextColor(tuiAccent).SetText(u.backend.lang.text(" ↑↓ Choose    PgUp/PgDn Review    Enter Select    Esc Cancel")), 1, 0, false)
	u.dialog(title, layout, 18, func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape:
			finish(false)
			return nil
		case tcell.KeyPgUp, tcell.KeyPgDn:
			body.InputHandler()(event, func(tview.Primitive) {})
			return nil
		}
		return event
	})
}

func (u *terminalUI) pickDialog(title string, labels []string, done func(int, error)) {
	choices := tview.NewList().ShowSecondaryText(false).SetSelectedStyle(tuiSelection)
	for i, label := range labels {
		choices.AddItem(label, "", 0, func() {
			u.closeDialog()
			done(i, nil)
		})
	}
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(choices, 0, 1, true).
		AddItem(tview.NewTextView().SetTextColor(tuiAccent).SetText(u.backend.lang.text(" ↑↓ Choose    Enter Continue    Esc Cancel")), 1, 0, false)
	u.dialog(title, layout, len(labels)+3, func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			u.closeDialog()
			done(0, errCancelled)
			return nil
		}
		return event
	})
}

func (u *terminalUI) contextDialog(source string, options []contextOption, done func([]string, error)) {
	table := tview.NewTable().SetSelectable(true, false).SetSelectedStyle(tuiSelection)
	checked := make([]bool, len(options))
	for i, option := range options {
		checked[i] = option.current
		table.SetCell(i, 0, tview.NewTableCell("").SetMaxWidth(3))
		table.SetCell(i, 1, tview.NewTableCell(tview.Escape(display(option.name))).SetMaxWidth(26))
		table.SetCell(i, 2, tview.NewTableCell(tview.Escape(display(option.detail))).SetExpansion(1))
		if option.current {
			table.Select(i, 0)
		}
	}
	drawChecks := func() {
		for i, check := range checked {
			mark := "□"
			if check {
				mark = "✓"
			}
			table.GetCell(i, 0).SetText(mark)
		}
	}
	drawChecks()
	hint := tview.NewTextView().SetTextColor(tuiAccent).SetText(u.backend.lang.text(" ↑↓ Move    Space Toggle    a Select all    Enter Continue    Esc Cancel"))
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(tview.NewTextView().SetWrap(false).SetText(display(source)), 1, 0, false).
		AddItem(table, 0, 1, true).
		AddItem(hint, 1, 0, false)
	u.dialog("Select contexts", layout, 18, func(event *tcell.EventKey) *tcell.EventKey {
		switch event.Key() {
		case tcell.KeyEscape:
			u.closeDialog()
			done(nil, errCancelled)
			return nil
		case tcell.KeyEnter:
			var names []string
			for i, check := range checked {
				if check {
					names = append(names, options[i].name)
				}
			}
			if len(names) == 0 {
				hint.SetText(u.backend.lang.text(" Select at least one context with Space, or Esc to cancel."))
			} else {
				u.closeDialog()
				done(names, nil)
			}
			return nil
		case tcell.KeyRune:
			switch event.Rune() {
			case ' ':
				i, _ := table.GetSelection()
				checked[i] = !checked[i]
				drawChecks()
				return nil
			case 'a':
				for i := range checked {
					checked[i] = true
				}
				drawChecks()
				return nil
			}
		}
		return event
	})
}

func (u *terminalUI) metadataDialog(context string, metadata catalog.Metadata, values suggestions, done func(catalog.Metadata, error)) {
	tr := u.backend.lang.text
	form := tview.NewForm().SetFieldBackgroundColor(tcell.ColorDarkSlateGray)
	input := func(label, value string) *tview.InputField {
		field := tview.NewInputField().SetLabel(tr(label)).SetText(display(value))
		form.AddFormItem(field)
		return field
	}
	name := input("Name", metadata.Name)
	group := input("Group", metadata.Group)
	tagField := input("Tags (comma-separated)", strings.Join(metadata.Tags, ", "))
	description := input("Description", metadata.Description)
	addSuggestions(group, values.groups, false)
	addSuggestions(tagField, values.tags, true)
	hint := tview.NewTextView().SetTextColor(tuiAccent).SetWrap(false).
		SetText(tr(" Tab / Shift-Tab Move    Enter Activate    Esc Cancel"))
	cancel := func() {
		u.closeDialog()
		done(metadata, errCancelled)
	}
	form.SetCancelFunc(cancel)
	form.AddButton(tr("Continue"), func() {
		metadata.Name = strings.TrimSpace(name.GetText())
		if err := metadata.Validate(); err != nil {
			hint.SetText(tr(" A name is required. Tab back to Name to edit."))
			return
		}
		metadata.Group = strings.TrimSpace(group.GetText())
		metadata.Tags = parseTags(tagField.GetText())
		metadata.Description = strings.TrimSpace(description.GetText())
		u.closeDialog()
		done(metadata, nil)
	}).AddButton(tr("Cancel"), cancel)
	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(form, 0, 1, true).
		AddItem(hint, 1, 0, false)
	u.dialog(fmt.Sprintf(tr("Management info · %s"), context), layout, 15, func(event *tcell.EventKey) *tcell.EventKey {
		return event
	})
}

func addSuggestions(field *tview.InputField, values []string, tags bool) {
	if len(values) == 0 {
		return
	}
	field.SetAutocompleteFunc(func(text string) []string {
		prefix, suffix := "", text
		if i := strings.LastIndex(text, ","); tags && i >= 0 {
			prefix, suffix = text[:i+1]+" ", strings.TrimLeft(text[i+1:], " ")
		}
		if suffix == "" {
			return nil
		}
		var options []string
		for _, value := range values {
			value = display(value)
			if !strings.EqualFold(value, suffix) && strings.HasPrefix(strings.ToLower(value), strings.ToLower(suffix)) {
				options = append(options, prefix+value)
			}
		}
		return options
	})
}

// 只有事件循环绘制弹窗；后台任务等待结果时不持有库锁。
func interact[T any](u *terminalUI, show func(func(T, error))) (T, error) {
	type reply struct {
		value T
		err   error
	}
	answer := make(chan reply, 1)
	u.screen.QueueUpdateDraw(func() {
		show(func(value T, err error) { answer <- reply{value, err} })
	})
	result := <-answer
	return result.value, result.err
}

func (u *terminalUI) ask(prompt string) (string, error) {
	return interact(u, func(done func(string, error)) {
		u.input(strings.TrimSpace(prompt), "", done)
	})
}

func (u *terminalUI) confirm(title, text, question string) error {
	accepted, err := interact(u, func(done func(bool, error)) {
		u.confirmDialog(title, strings.TrimSpace(text), u.backend.lang.text(question), done)
	})
	if err != nil {
		return err
	}
	if !accepted {
		return errCancelled
	}
	return nil
}

func (u *terminalUI) editMetadata(context string, metadata *catalog.Metadata, values suggestions) error {
	edited, err := interact(u, func(done func(catalog.Metadata, error)) {
		u.metadataDialog(context, *metadata, values, done)
	})
	if err == nil {
		*metadata = edited
	}
	return err
}

func (u *terminalUI) run(title string, operation func(app) error) {
	_, _, width, _ := u.pages.GetRect()
	u.runTask(title, func() (string, error) {
		var output bytes.Buffer
		a := u.backend
		a.out = tableOutput{Writer: &output, width: min(width, dialogWidth) - 4}
		a.terminal = false // TUI 已接管终端，不能再启动独立选择器。
		a.console = console{
			out:          &output,
			askFunc:      u.ask,
			confirmFunc:  func(question string) error { return u.confirm(title, "", question) },
			metadataFunc: u.editMetadata,
		}
		err := operation(a)
		return output.String(), err
	})
}

func (u *terminalUI) runTask(title string, operation func() (string, error)) {
	u.busy = true
	u.renderBusy(title)
	go func() {
		text, err := operation()
		u.screen.QueueUpdateDraw(func() {
			u.busy = false
			u.renderKeys()
			if errors.Is(err, errCancelled) {
				return
			}
			cancelled := errors.Is(err, context.Canceled)
			if cancelled {
				text, err = "", nil
			}
			text = strings.TrimSpace(text)
			lang := u.backend.lang
			err = lang.localize(err)
			if reloadErr := u.reload(); reloadErr != nil {
				err = errors.Join(err, lang.localize(reloadErr))
			}
			if err != nil {
				text += fmt.Sprintf("\n\n%s", display(err.Error()))
			} else if cancelled {
				return
			}
			if text == "" {
				text = lang.text("Done.")
			}
			u.message(title, strings.TrimSpace(text))
		})
	}()
}

func (u *terminalUI) renderBusy(title string) {
	text := " " + u.backend.lang.text(title) + " …"
	if u.cancelBusy != nil {
		text += u.backend.lang.text("  Esc Cancel operation")
	}
	u.keys.SetText(text)
}

// 用例决定取消是否早于提交，不覆盖已经完成的结果。
func (u *terminalUI) cancellable(title string, operation func(context.Context) error) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	u.screen.QueueUpdateDraw(func() {
		u.cancelBusy = cancel
		u.renderBusy(title)
	})
	err := operation(ctx)
	u.screen.QueueUpdateDraw(func() {
		u.cancelBusy = nil
		u.renderBusy(title)
	})
	return err
}
