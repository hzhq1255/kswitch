package terminal

import (
	"fmt"
	"io"
	"os"

	"github.com/hzhq1255/kubenav/internal/commands/activation"
	"github.com/spf13/cobra"
)

func (a app) remove(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	plan, err := a.environment.PlanRemoval(item.ID, os.Getenv("KUBECONFIG"))
	tr := a.lang.text
	if plan != nil {
		writeRemovalPreview(a.console.out, a.lang, plan.Preview(), err == nil)
	}
	if err != nil {
		return err
	}
	if err := a.console.confirm(tr("Delete this entry and its credential file?")); err != nil {
		return err
	}
	return plan.Commit()
}

func writeRemovalPreview(out io.Writer, lang language, preview activation.RemovalPreview, includeReferences bool) {
	tr := lang.text
	fmt.Fprintf(out, tr("Delete %s (%s) | API Server: %s\nConfig: %s\n"),
		display(preview.Entry.Name), preview.Entry.ID, display(preview.Server), display(preview.Path))
	if !includeReferences {
		return
	}
	fmt.Fprintln(out, tr("Global default: not referenced"))
	for _, ref := range preview.References {
		if ref.Err != nil {
			fmt.Fprintf(out, tr("Could not check KUBECONFIG path: %s\n"), display(ref.Path))
		} else {
			fmt.Fprintf(out, tr("Current shell's KUBECONFIG references this entry via %s\n"), display(ref.Path))
		}
	}
	fmt.Fprintln(out, tr("Other shells may still reference this config; they cannot be checked here."))
}

func (a app) newRemoveCommand() *cobra.Command {
	return exactCommand("rm [NAME|ID]", "Preview references, then confirm deletion", func(args []string) error {
		if len(args) == 0 {
			return a.remove("")
		}
		if len(args) > 1 {
			return flagSyntax
		}
		return a.remove(args[0])
	})
}
