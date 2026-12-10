package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/gdamore/tcell/v2"
	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/spf13/cobra"
)

func (a app) newNamespaceCommand() *cobra.Command {
	return exactCommand("ns [NAMESPACE]", "Switch the effective namespace", func(args []string) error {
		env := os.Getenv("KUBECONFIG")
		var namespace string
		switch len(args) {
		case 0:
			var err error
			namespace, err = a.chooseNamespace(env)
			if err != nil {
				return err
			}
		case 1:
			namespace = args[0]
		default:
			return flagSyntax
		}
		change, err := a.namespaces.Switch(env, namespace)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(a.out, a.lang.text("Switched namespace to %s (%s)\n"), display(change.Namespace), display(change.Name))
		return err
	})
}

func (a app) chooseNamespace(env string) (string, error) {
	if a.terminal {
		return a.chooseInteractiveNamespace(nil, env)
	}
	// 重定向了输入但没有提供选择时，不查询集群，也不显示无法操作的菜单。
	if _, err := a.console.in.Peek(1); errors.Is(err, io.EOF) {
		return "", errors.New("specify a namespace with 'kubenav ns NAMESPACE' when not in an interactive terminal")
	} else if err != nil {
		return "", err
	}
	candidates, err := a.namespaces.Candidates(env, defaultProbeTimeout)
	if err != nil {
		return "", err
	}
	active, err := a.environment.Current(env)
	if err != nil {
		return "", err
	}
	return a.chooseNumberedNamespace(candidates.Names, active.Details.Namespace, a.namespaceHint(candidates))
}

func (a app) chooseInteractiveNamespace(screen tcell.Screen, env string) (string, error) {
	local, err := a.namespaces.LocalCandidates(env)
	if err != nil {
		return "", err
	}
	return a.chooseNamespaceOnScreen(screen, local.Names, local.Current, func(ctx context.Context) (activation.NamespaceCandidates, error) {
		return a.namespaces.CandidatesContext(ctx, env, defaultProbeTimeout)
	})
}

func (a app) namespaceHint(candidates activation.NamespaceCandidates) string {
	if !candidates.Online && candidates.Reason != "" {
		return fmt.Sprintf(a.lang.text("Server namespaces unavailable (%s); showing local candidates."), a.lang.text(candidates.Reason))
	}
	return ""
}

func (a app) chooseNumberedNamespace(names []string, current, hint string) (string, error) {
	if hint != "" {
		fmt.Fprintln(a.console.out, hint)
	}
	if len(names) == 0 {
		return "", errors.New("No matching namespaces")
	}
	fmt.Fprintln(a.console.out, a.lang.text("Choose a namespace (* = current)"))
	for i, name := range names {
		fmt.Fprintf(a.console.out, "%d. %1s %s\n", i+1, currentMark(name, current), display(name))
	}
	answer, err := a.console.ask(a.lang.text("Enter a number (q or Enter to cancel): "))
	if err != nil {
		return "", err
	}
	if answer == "" || answer == "q" {
		return "", errCancelled
	}
	number, err := strconv.Atoi(answer)
	if err != nil || number < 1 || number > len(names) {
		return "", errors.New("invalid selection")
	}
	return names[number-1], nil
}
