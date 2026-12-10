package terminal

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func (a app) use(query string, local bool) error {
	title := "Global default · Choose a context"
	if local {
		title = "Current session · Choose a context"
	}
	item, err := a.chooseWithTitle(query, title)
	if err != nil {
		return err
	}
	if !local {
		return a.switchDefault(item.ID)
	}
	target, err := a.environment.ShellPath(item.ID)
	if err != nil {
		return err
	}
	// 原始路径与给 zsh 包装函数的本地化提示分开输出。
	if a.shellWrapper {
		message := fmt.Sprintf(a.lang.text("Switched (env): %s"), display(target))
		if _, err := fmt.Fprintln(a.out, "KSWITCH-ENV "+message); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(a.out, target)
	return err
}

func (a app) switchDefault(id string) error {
	entry, err := a.environment.SwitchDefault(id)
	if err == nil {
		fmt.Fprintf(a.out, a.lang.text("Global default: %s (%s)\n"), display(entry.Name), entry.ID)
	}
	return err
}

type currentOutput string

const (
	currentDetails    currentOutput = ""
	currentPrompt     currentOutput = "prompt"
	currentConfigName currentOutput = "get-config-name"
	currentContext    currentOutput = "get-context"
	currentUser       currentOutput = "get-user"
	currentCluster    currentOutput = "get-cluster"
	currentNamespace  currentOutput = "get-namespace"
)

var currentFields = [...]struct {
	mode currentOutput
	help string
}{
	{currentConfigName, "Print only the effective config name"},
	{currentContext, "Print only the effective context name"},
	{currentUser, "Print only the kubeconfig user name"},
	{currentCluster, "Print only the kubeconfig cluster name"},
	{currentNamespace, "Print only the effective namespace"},
}

func currentMode(args []string) (currentOutput, bool) {
	if len(args) == 0 {
		return currentDetails, true
	}
	if len(args) == 1 {
		if args[0] == "--prompt" {
			return currentPrompt, true
		}
		for _, field := range currentFields {
			if args[0] == "--"+string(field.mode) {
				return field.mode, true
			}
		}
	}
	return currentDetails, false
}

func (a app) newCurrentCommand() *cobra.Command {
	cmd := exactCommand(currentCommandName, "Show the effective kubeconfig", func(args []string) error {
		mode, ok := currentMode(args)
		if !ok {
			return flagSyntax
		}
		return a.current(mode)
	})
	for _, field := range currentFields {
		cmd.Flags().Bool(string(field.mode), false, field.help)
	}
	return cmd
}

func (a app) current(mode currentOutput) error {
	active, err := a.environment.Current(os.Getenv("KUBECONFIG"))
	if err != nil {
		return err
	}
	details := active.Details
	name := details.Context
	if active.Managed != nil {
		name = active.Managed.Name
	}
	if mode == currentPrompt {
		fmt.Fprintf(a.out, "%s\n%s\n%s\n", display(name), display(details.Context), display(details.Namespace))
		return nil
	}
	if mode != currentDetails {
		var value string
		switch mode {
		case currentConfigName:
			value = name
		case currentContext:
			value = details.Context
		case currentUser:
			value = details.User
		case currentCluster:
			value = details.Cluster
		case currentNamespace:
			value = details.Namespace
			if value == "" {
				value = "default"
			}
		}
		_, err := fmt.Fprintln(a.out, display(value))
		return err
	}
	tr := a.lang.text
	fmt.Fprintf(a.out, tr("Context: %s\nAPI Server: %s\nUser: %s\nNamespace: %s\n"),
		display(details.Context), display(details.Server), display(details.User), display(details.Namespace))
	var sources []string
	for _, source := range active.Sources {
		if source != "" {
			sources = append(sources, display(source))
		}
	}
	fmt.Fprintf(a.out, tr("Config sources (precedence order): %s\nEffective context from: %s\nCluster from: %s\n"),
		strings.Join(sources, " : "), display(active.ContextSource), display(active.ClusterSource))
	if details.User != "" {
		fmt.Fprintf(a.out, tr("User from: %s\n"), display(active.UserSource))
	}
	if active.Managed != nil {
		fmt.Fprintf(a.out, tr("Managed: %s (%s)\n"), display(name), active.Managed.ID)
	}
	return nil
}
