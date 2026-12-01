package main

import (
	"errors"
	"fmt"
	"strings"
)

const tuiActions = `list, search TEXT, group GROUP, status STATUS, show ID, import [FILE], refresh [FILE],
edit [ID], probe [ID|--all], use [ID], rm [ID], backup [FILE], restore [FILE], current, help, quit`

func (a app) tui() error {
	fmt.Fprintln(a.out, "KSwitch library:", display(a.store.Root))
	fmt.Fprintln(a.out, tuiActions)
	fmt.Fprintln(a.out, "show remembers a selection for edit, probe, use and rm. Omit a filter's value to clear it.")
	var query, group, probeStatus, selected string
	for {
		rows, err := a.catalog()
		if err != nil {
			return err
		}
		global := "unmanaged or unset"
		defaultPath := resolvedPath(a.defaultPath())
		for _, item := range rows {
			if defaultPath == a.store.Path(item.ID) {
				global = item.Name + " (" + item.ID + ")"
				break
			}
		}
		visible := filterRows(rows, query, group, probeStatus)
		fmt.Fprintf(a.out, "\nGlobal default: %s | search=%s group=%s status=%s\n",
			display(global), display(query), display(group), display(probeStatus))
		a.table(visible)
		line, err := a.console.ask("kswitch> ")
		if errors.Is(err, errCancelled) {
			return nil
		}
		if err != nil {
			return err
		}
		action, value, _ := strings.Cut(line, " ")
		value = strings.TrimSpace(value)
		target := value
		if target == "" {
			target = selected
		}
		switch action {
		case "quit", "q", "exit":
			return nil
		case "", "list":
		case "help", "?":
			fmt.Fprintln(a.out, tuiActions)
		case "search", "/":
			query = value
		case "group":
			group = value
		case "status":
			probeStatus = value
		case "show":
			item, selectionErr := a.choose(target)
			if selectionErr == nil {
				selected = item.ID
				a.showItem(item)
			}
			err = selectionErr
		case "edit":
			err = a.edit(target)
		case "use":
			err = a.use(append([]string{"--"}, optionalArg(target)...))
		case "probe":
			err = a.probe(optionalArg(target))
		case "rm":
			err = a.remove(target)
			if err == nil {
				selected = ""
			}
		case "import":
			err = a.importCommand(importArgs(nil, value))
		case "refresh":
			err = a.importCommand(importArgs([]string{"--refresh"}, value))
		case "backup":
			value, err = a.tuiPath("Backup output path", value)
			if err == nil {
				err = a.backup(value)
			}
		case "restore":
			value, err = a.tuiPath("Backup input path", value)
			if err == nil {
				root, askErr := a.console.ask("Empty destination library (Enter uses this library): ")
				switch {
				case askErr != nil:
					err = askErr
				case root != "":
					err = a.restore([]string{"--to", root, "--", value})
				default:
					err = a.restore([]string{"--", value})
				}
			}
		case "current":
			err = a.current(false)
		default:
			err = errors.New("unknown action; enter help for the menu")
		}
		if err != nil {
			fmt.Fprintln(a.console.out, "kswitch:", display(err.Error()))
		}
	}
}

func optionalArg(value string) []string {
	if value == "" {
		return nil
	}
	return []string{value}
}

func importArgs(prefix []string, path string) []string {
	if path == "" {
		return prefix
	}
	return append(prefix, "--", path)
}

func (a app) tuiPath(label, value string) (string, error) {
	if value != "" {
		return value, nil
	}
	value, err := a.console.ask(label + " (empty to cancel): ")
	if value == "" && err == nil {
		err = errCancelled
	}
	return value, err
}
