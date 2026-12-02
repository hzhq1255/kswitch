package terminal

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/hzhq1255/kswitch/internal/workspace"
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
	a := app{workspace: workspace.New(home, store), out: out, console: console{in: bufio.NewReader(in), out: stderr, lang: lang},
		terminal: isTerminal(in), lang: lang, shellWrapper: shellWrapper}
	return a.dispatch(args)
}

func shellDataCommand(args []string) bool {
	return (len(args) == 1 && args[0] == "__complete") ||
		(len(args) == 2 && args[0] == "current" && args[1] == "--prompt")
}

func (a app) dispatch(args []string) error {
	if len(args) == 0 {
		return a.use(nil)
	}
	rest := args[1:]
	switch args[0] {
	case "use":
		return a.use(rest)
	case "current":
		if len(rest) == 0 {
			return a.current(false)
		}
		if len(rest) == 1 && rest[0] == "--prompt" {
			return a.current(true)
		}
		return flagSyntax
	case "ls":
		fs := flags("ls")
		group := fs.String("group", "", "")
		probeStatus := fs.String("status", "", "")
		if fs.Parse(rest) != nil {
			return flagSyntax
		}
		return a.list(strings.Join(fs.Args(), " "), *group, *probeStatus)
	case "show", "edit":
		if len(rest) > 1 {
			return flagSyntax
		}
		query := strings.Join(rest, "")
		if args[0] == "show" {
			return a.show(query)
		}
		return a.edit(query)
	case "import":
		return a.importCommand(rest)
	case "probe":
		return a.probe(rest)
	case "rm":
		if len(rest) > 1 {
			return flagSyntax
		}
		return a.remove(strings.Join(rest, ""))
	case "backup":
		if len(rest) != 1 {
			return flagSyntax
		}
		return a.backup(rest[0])
	case "restore":
		return a.restore(rest)
	case "tui":
		if len(rest) != 0 {
			return flagSyntax
		}
		return a.tui()
	case "__complete":
		entries, err := a.workspace.Entries()
		if err != nil {
			return err
		}
		for _, entry := range entries {
			fmt.Fprintf(a.out, "%s\n%s\n", entry.ID, display(entry.Name))
		}
		return nil
	case "-e", "--env":
		return a.use(args)
	default:
		if len(args) != 1 || strings.HasPrefix(args[0], "-") {
			return flagSyntax
		}
		return a.use(args)
	}
}
