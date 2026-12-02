package terminal

import (
	"fmt"
	"os"

	"github.com/hzhq1255/kswitch/internal/workspace"
)

func (a app) remove(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	return a.removeItem(item)
}

func (a app) removeItem(item workspace.Item) error {
	path := a.workspace.ConfigPath(item.ID)
	tr := a.lang.text
	fmt.Fprintf(a.console.out, tr("Delete %s (%s) | API Server: %s\nConfig: %s\n"),
		display(item.Name), item.ID, display(item.Server), display(path))
	refs, err := a.workspace.PreviewRemoval(item.ID, os.Getenv("KUBECONFIG"))
	if err != nil {
		return err
	}
	fmt.Fprintln(a.console.out, tr("Global default: not referenced"))
	for _, ref := range refs {
		if ref.Err != nil {
			fmt.Fprintf(a.console.out, tr("Could not check KUBECONFIG path: %s\n"), display(ref.Path))
		} else {
			fmt.Fprintf(a.console.out, tr("Current shell's KUBECONFIG references this entry via %s\n"), display(ref.Path))
		}
	}
	fmt.Fprintln(a.console.out, tr("Other shells may still reference this config; they cannot be checked here."))
	if err := a.console.confirm(tr("Delete this entry and its credential file?")); err != nil {
		return err
	}
	return a.workspace.Remove(item.Entry)
}
