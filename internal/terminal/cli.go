package terminal

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/hzhq1255/kswitch/internal/library"
	"golang.org/x/term"
)

const usage = `KSwitch manages standalone Kubernetes contexts.

  kswitch [NAME|ID]                     Search and switch the global default
  kswitch use [-e|--env] [NAME|ID]      Switch; -e requires the zsh wrapper
  kswitch current                       Show the effective kubeconfig
  kswitch ls [--group GROUP] [--status STATUS] [QUERY]
  kswitch show [NAME|ID]                Show config details
  kswitch edit [NAME|ID]                Edit management info
  kswitch import [OPTIONS] [FILE]       Select contexts, edit, preview, confirm
    --legacy                            Read old ~/.kube/config-* files
    --ssh HOST [--remote-path PATH]      Read via existing OpenSSH configuration
    --context NAME (repeatable) | --all-contexts
    --name NAME --group GROUP --tags TAG,TAG --description TEXT
    --no-edit                           Use initial metadata; still confirm
    --refresh                           Refresh matching source + context in place
  kswitch probe [--timeout 5s] [NAME|ID | --all]
  kswitch rm [NAME|ID]                   Preview references, then confirm deletion
  kswitch backup FILE                    Export private, versioned library backup
  kswitch restore [--to LIBRARY] FILE    Validate, preview and restore to an empty library
  kswitch tui                            Open the terminal library manager

  Set "language" (zh-CN, en or auto) in ~/.config/kswitch/config.json.
`

var flagSyntax = errors.New("invalid arguments; see 'kswitch help'")

func flags(command string) *flag.FlagSet {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func run(args []string, in io.Reader, out, stderr io.Writer) (err error) {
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
		fmt.Fprint(out, lang.text(usage))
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
	return a.dispatch(args)
}

func shellDataCommand(args []string) bool {
	return (len(args) == 1 && args[0] == "__complete") ||
		(len(args) > 0 && args[0] == "current" && promptArgs(args[1:]))
}
