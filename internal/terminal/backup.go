package terminal

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/hzhq1255/kswitch/internal/workspace"
)

func (a app) backup(path string) error {
	path, err := a.workspace.Backup(path)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, a.lang.text("Backup saved: %s\n"), display(path))
	return nil
}

func (a app) restore(args []string) error {
	fs := flags("restore")
	root := fs.String("to", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 1 {
		return flagSyntax
	}
	return a.restoreTo(fs.Arg(0), *root)
}

func (a app) restoreTo(path, root string) error {
	target, err := a.workspace.Restore(path, root, func(preview workspace.RestorePreview) error {
		tr := a.lang.text
		fmt.Fprintf(a.console.out, tr("Restore preview\nEntries: %d\nTarget: %s\n"), preview.Count, display(preview.Target))
		for _, dependency := range slices.SortedFunc(maps.Keys(preview.Dependencies), cmp.Compare[string]) {
			fmt.Fprintf(a.console.out, "%s: %d\n", tr(dependency), preview.Dependencies[dependency])
		}
		fmt.Fprintln(a.console.out, tr("Probe results are historical. Global default and KUBECONFIG will not change."))
		return a.console.confirm(tr("Restore to this empty library?"))
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, a.lang.text("Restored library: %s\n"), display(target))
	return nil
}
