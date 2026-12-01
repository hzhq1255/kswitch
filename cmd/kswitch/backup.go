package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/hzhq1255/kswitch/internal/backup"
	"github.com/hzhq1255/kswitch/internal/library"
)

func (a app) backup(path string) error {
	path, err := a.absolute(path)
	if err != nil {
		return err
	}
	if err := backup.Create(a.store, path); err != nil {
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
	path, err := a.absolute(fs.Arg(0))
	if err != nil {
		return err
	}
	store := a.store
	if *root != "" {
		target, err := a.absolute(*root)
		if err != nil {
			return err
		}
		store, err = library.New(target)
		if err != nil {
			return err
		}
	}
	if err := backup.Restore(store, path, func(preview backup.Preview) error {
		tr := a.lang.text
		fmt.Fprintf(a.console.out, tr("Restore preview\nEntries: %d\nTarget: %s\n"), preview.Count, display(store.Root))
		for _, dependency := range slices.SortedFunc(maps.Keys(preview.Dependencies), cmp.Compare[string]) {
			fmt.Fprintf(a.console.out, "%s: %d\n", tr(dependency), preview.Dependencies[dependency])
		}
		fmt.Fprintln(a.console.out, tr("Probe results are historical. Global default and KUBECONFIG will not change."))
		return a.console.confirm(tr("Restore to this empty library?"))
	}); err != nil {
		return err
	}
	fmt.Fprintf(a.out, a.lang.text("Restored library: %s\n"), display(store.Root))
	return nil
}
