package terminal

import (
	"bufio"
	"errors"
	"io"
	"os"

	"github.com/hzhq1255/kubenav/internal/library"
	"golang.org/x/term"
)

var flagSyntax = errors.New("invalid arguments; see 'kubenav help'")

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func run(args []string, in io.Reader, out, stderr io.Writer) (err error) {
	// 至少带两个参数，保留同名条目的单名称简写。
	if len(args) > 1 && args[0] == "__command_metadata" &&
		((len(args) == 2 && args[1] == "commands") || (len(args) == 3 && args[1] == "flags")) {
		writeCommandMetadata(out, (app{}).cobraRoot(), args[1:])
		return nil
	}
	home, configRoot, root, err := paths()
	if err != nil {
		return err
	}
	lang := english
	if !shellDataCommand(args) {
		lang, err = loadLanguage(configRoot)
		if err != nil {
			return err
		}
	}
	wrapper := os.Getenv("_KSWITCH_ZSH_WRAPPER")
	shellWrapper := wrapper == "1" || wrapper == "tty"
	defer func() { err = lang.localize(err) }()

	if len(args) > 0 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		writeCLIHelp(out, lang, (app{}).cobraRoot())
		return nil
	}
	store, err := library.New(root)
	if err != nil {
		return err
	}
	a := newApp(home, store)
	a.out = out
	a.console = console{in: bufio.NewReader(in), out: stderr, lang: lang}
	a.terminal = isTerminal(in)
	a.lang = lang
	a.shellWrapper = shellWrapper
	return a.executeCobra(args)
}

func shellDataCommand(args []string) bool {
	if len(args) == 2 && args[0] == currentCommandName {
		_, valid := currentMode(args[1:])
		return valid
	}
	return len(args) == 1 && args[0] == "__complete"
}
