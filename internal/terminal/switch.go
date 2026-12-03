package terminal

import (
	"fmt"
	"os"
	"strings"
)

func (a app) use(args []string) error {
	local := false
	if len(args) > 0 && (args[0] == "-e" || args[0] == "--env") {
		local, args = true, args[1:]
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) > 1 {
		return flagSyntax
	}
	item, err := a.choose(strings.Join(args, ""))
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

func (a app) current(prompt bool) error {
	active, err := a.environment.Current(os.Getenv("KUBECONFIG"))
	if err != nil {
		return err
	}
	details := active.Details
	name := details.Context
	if active.Managed != nil {
		name = active.Managed.Name
	}
	if prompt {
		fmt.Fprintf(a.out, "%s\n%s\n%s\n", display(name), display(details.Context), display(details.Namespace))
		return nil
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

func promptArgs(args []string) bool {
	return len(args) == 1 && args[0] == "--prompt"
}

func (a app) currentCommand(args []string) error {
	if len(args) == 0 {
		return a.current(false)
	}
	if promptArgs(args) {
		return a.current(true)
	}
	return flagSyntax
}
