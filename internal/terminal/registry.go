package terminal

import "strings"

var commands = map[string]func(app, []string) error{
	"use":        app.use,
	"current":    app.currentCommand,
	"ls":         app.listCommand,
	"show":       app.showCommand,
	"edit":       app.editCommand,
	"import":     app.importCommand,
	"probe":      app.probe,
	"rm":         app.removeCommand,
	"backup":     app.backupCommand,
	"restore":    app.restore,
	"tui":        app.tuiCommand,
	"__complete": app.completeCommand,
}

func (a app) dispatch(args []string) error {
	if len(args) == 0 {
		return a.use(nil)
	}
	name := args[0]
	if command, ok := commands[name]; ok {
		return command(a, args[1:])
	}
	// 兼容会话切换和单名称简写；同名子命令始终优先。
	if name == "-e" || name == "--env" || (len(args) == 1 && !strings.HasPrefix(name, "-")) {
		return a.use(args)
	}
	return flagSyntax
}
