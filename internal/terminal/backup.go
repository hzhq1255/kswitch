package terminal

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/hzhq1255/kswitch/internal/commands/transfer"
	"github.com/spf13/cobra"
)

func (a app) backup(path string) error {
	path, err := a.transfer.Backup(path)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, a.lang.text("Backup saved: %s\n"), display(path))
	return nil
}

func (a app) newRestoreCommand() *cobra.Command {
	return flagCommand("restore FILE", "Validate, preview and restore to an empty library", func(fs *flag.FlagSet) func([]string) error {
		root := fs.String("to", "", "Restore to this library instead of the active library")
		return func(args []string) error {
			if len(args) != 1 {
				return flagSyntax
			}
			return a.restoreTo(args[0], *root)
		}
	})
}

func (a app) restoreTo(path, root string) error {
	target, err := a.transfer.Restore(path, root, func(preview transfer.RestorePreview) error {
		writeRestorePreview(a.console.out, a.lang, preview)
		return a.console.confirm(a.lang.text("Restore to this empty library?"))
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, a.lang.text("Restored library: %s\n"), display(target))
	return nil
}

func writeRestorePreview(out io.Writer, lang language, preview transfer.RestorePreview) {
	tr := lang.text
	fmt.Fprintf(out, tr("Restore preview\nEntries: %d\nTarget: %s\n"), preview.Count, display(preview.Target))
	for _, dependency := range slices.SortedFunc(maps.Keys(preview.Dependencies), cmp.Compare[string]) {
		fmt.Fprintf(out, "%s: %d\n", tr(dependency), preview.Dependencies[dependency])
	}
	fmt.Fprintln(out, tr("Probe results are historical. Global default and KUBECONFIG will not change."))
}

func (a app) newBackupCommand() *cobra.Command {
	return exactCommand("backup FILE", "Export a private, versioned library backup", func(args []string) error {
		if len(args) != 1 {
			return flagSyntax
		}
		return a.backup(args[0])
	})
}
