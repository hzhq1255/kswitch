package terminal

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const (
	useCommandName     = "use"
	currentCommandName = "current"
)

func (a app) executeCobra(args []string) error {
	root := a.cobraRoot()
	if len(args) > 0 && args[0] == "__complete" {
		return a.completeCommand(args[1:])
	}
	if len(args) > 0 {
		name := args[0]
		for _, cmd := range root.Commands() {
			if name == cmd.Name() {
				root.SetArgs(args)
				return root.Execute()
			}
		}
		if !envArg(name) && (len(args) != 1 || strings.HasPrefix(name, "-")) {
			return flagSyntax
		}
	}
	// 裸调用、会话切换简写和单名称简写统一走 use。
	root.SetArgs(append([]string{useCommandName}, args...))
	return root.Execute()
}

func (a app) cobraRoot() *cobra.Command {
	root := &cobra.Command{
		Use:               "kswitch",
		SilenceErrors:     true,
		SilenceUsage:      true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	root.SetIn(a.console.in)
	root.SetOut(a.out)
	root.SetErr(a.console.out)
	use := exactCommand(useCommandName+" [NAME|ID]", "Switch; -e requires the zsh wrapper", func(args []string) error {
		local := len(args) > 0 && envArg(args[0])
		if local {
			args = args[1:]
		}
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		switch len(args) {
		case 0:
			return a.use("", local)
		case 1:
			return a.use(args[0], local)
		default:
			return flagSyntax
		}
	})
	use.Flags().BoolP("env", "e", false, "Switch the current zsh session")
	current := exactCommand(currentCommandName, "Show the effective kubeconfig", func(args []string) error {
		prompt := promptArgs(args)
		if len(args) != 0 && !prompt {
			return flagSyntax
		}
		return a.current(prompt)
	})
	root.AddCommand(
		use, current,
		a.newListCommand(), a.newShowCommand(), a.newEditCommand(), a.newImportCommand(),
		a.newProbeCommand(), a.newRemoveCommand(), a.newBackupCommand(), a.newRestoreCommand(), a.newTUICommand(),
	)
	return root
}

// Cobra 负责注册和分派；保留旧语法，不让全局帮助或 pflag 抢占形似选项的位置参数。
func exactCommand(use, short string, run func([]string) error) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error { return run(args) },
	}
}

// 同一份 FlagSet 用于旧语法解析和 Cobra 元数据。标准库接受单横杠长选项，
// 并在首个位置参数处停止解析，这两点都与 pflag 默认语法不同。
func flagCommand(use, short string, define func(*flag.FlagSet) func([]string) error) *cobra.Command {
	fs := flag.NewFlagSet(strings.Fields(use)[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	run := define(fs)
	cmd := exactCommand(use, short, func(args []string) error {
		if err := fs.Parse(args); err != nil {
			return flagSyntax
		}
		return run(fs.Args())
	})
	cmd.Flags().AddGoFlagSet(fs)
	return cmd
}

func writeCLIHelp(out io.Writer, lang language, root *cobra.Command) {
	t := lang.text
	fmt.Fprintln(out, t("KSwitch manages standalone Kubernetes contexts."))
	fmt.Fprintln(out)
	fmt.Fprintf(out, "  kswitch %s  %s\n", t("[NAME|ID]"), t("Search and switch the global default"))
	for _, cmd := range root.Commands() {
		fmt.Fprintf(out, "  kswitch %-24s %s\n", cmd.Name()+t(strings.TrimPrefix(cmd.Use, cmd.Name())), t(cmd.Short))
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			fmt.Fprintf(out, "    %-24s %s\n", strings.Join(flagNames(f), ", "), t(f.Usage))
		})
	}
	fmt.Fprintf(out, "\n  %s\n", t(`Set "language" (zh-CN, en or auto) in ~/.config/kswitch/config.json.`))
}

func flagNames(f *pflag.Flag) []string {
	names := []string{"--" + f.Name}
	if f.Shorthand != "" {
		names = append([]string{"-" + f.Shorthand}, names...)
	}
	return names
}

// 元数据独立于旧版 __complete 的条目 ID/名称协议，也不初始化配置库。
func writeCommandMetadata(out io.Writer, root *cobra.Command, args []string) {
	if len(args) == 1 {
		for _, cmd := range root.Commands() {
			fmt.Fprintln(out, cmd.Name())
		}
		fmt.Fprintln(out, "help")
		return
	}
	for _, cmd := range root.Commands() {
		if cmd.Name() != args[1] {
			continue
		}
		cmd.Flags().VisitAll(func(f *pflag.Flag) {
			for _, name := range flagNames(f) {
				fmt.Fprintln(out, name)
			}
		})
		return
	}
}

func envArg(arg string) bool {
	return arg == "-e" || arg == "--env"
}

func promptArgs(args []string) bool {
	return len(args) == 1 && args[0] == "--prompt"
}
