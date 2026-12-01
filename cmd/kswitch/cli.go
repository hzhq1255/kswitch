package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hzhq1255/kswitch/internal/library"
	"golang.org/x/term"
)

const usage = `KSwitch manages standalone Kubernetes contexts.

  kswitch [--lang zh-CN|en|auto] COMMAND  Choose the output language for a command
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
  kswitch tui [--lang zh-CN|en|auto]     Open the terminal library manager
`

func isTerminal(stream any) bool {
	file, ok := stream.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func run(args []string, in io.Reader, out, stderr io.Writer) (err error) {
	setting := ""
	fallback := english
	wrapper := os.Getenv("_KSWITCH_ZSH_WRAPPER")
	shellWrapper := wrapper == "1" || wrapper == "tty"
	if isTerminal(out) || wrapper == "tty" {
		fallback = simplifiedChinese
	}
	if len(args) > 0 {
		switch {
		case args[0] == "--lang":
			if len(args) < 2 || args[1] == "" || strings.HasPrefix(args[1], "-") {
				lang, _ := selectLanguage("", fallback)
				return lang.localize(flagSyntax)
			}
			setting, args = args[1], args[2:]
		case strings.HasPrefix(args[0], "--lang="):
			setting, args = strings.TrimPrefix(args[0], "--lang="), args[1:]
		}
	}
	if len(args) > 0 && args[0] == "tui" {
		fallback = simplifiedChinese
		fs := flags("tui")
		fs.StringVar(&setting, "lang", setting, "")
		if fs.Parse(args[1:]) != nil || fs.NArg() != 0 {
			lang, _ := selectLanguage(setting, fallback)
			return lang.localize(flagSyntax)
		}
		args = args[:1]
	}
	lang, err := selectLanguage(setting, fallback)
	if err != nil {
		return err
	}
	defer func() { err = lang.localize(err) }()

	if len(args) > 0 && (args[0] == "help" || args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(out, lang.text(usage))
		return nil
	}
	home, root, err := paths()
	if err != nil {
		return err
	}
	store, err := library.New(root)
	if err != nil {
		return err
	}
	a := app{home: home, store: store, out: out, console: console{in: bufio.NewReader(in), out: stderr, lang: lang},
		terminal: isTerminal(in), lang: lang, shellWrapper: shellWrapper}
	return a.dispatch(args)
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
		return a.tui()
	case "__complete":
		entries, err := a.entries()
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
