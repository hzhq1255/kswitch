package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hzhq1255/kswitch/internal/library"
)

func (a app) remove(query string) error {
	item, err := a.choose(query)
	if err != nil {
		return err
	}
	path := a.store.Path(item.ID)
	tr := a.lang.text
	fmt.Fprintf(a.console.out, tr("Delete %s (%s) | API Server: %s\nConfig: %s\n"),
		display(item.Name), item.ID, display(item.Server), display(path))
	global, err := references(a.defaultPath(), path)
	if err != nil {
		return err
	}
	if global {
		return errors.New("this entry is the global default; switch it before deleting")
	}
	fmt.Fprintln(a.console.out, tr("Global default: not referenced"))
	for _, source := range filepath.SplitList(os.Getenv("KUBECONFIG")) {
		found, err := references(source, path)
		if err != nil {
			fmt.Fprintf(a.console.out, tr("Could not check KUBECONFIG path: %s\n"), display(source))
		}
		if found {
			fmt.Fprintf(a.console.out, tr("Current shell's KUBECONFIG references this entry via %s\n"), display(source))
		}
	}
	fmt.Fprintln(a.console.out, tr("Other shells may still reference this config; they cannot be checked here."))
	if err := a.console.confirm(tr("Delete this entry and its credential file?")); err != nil {
		return err
	}
	return a.defaultLock(func() error {
		return a.store.With(func(tx *library.Session) error {
			fresh, err := find(tx, item.ID)
			if err != nil {
				return err
			}
			if fresh.Name != item.Name || fresh.Digest != item.Digest {
				return errors.New("entry changed after preview; re-run rm")
			}
			global, err := references(a.defaultPath(), path)
			if err != nil {
				return err
			}
			if global {
				return errors.New("this entry became the global default; switch it before deleting")
			}
			if err := syncDefault(a.defaultPath()); err != nil {
				return fmt.Errorf("cannot make default entry durable before deletion: %w", err)
			}
			return tx.Apply([]library.Change{{Entry: fresh, Delete: true}})
		})
	})
}

func references(path, target string) (bool, error) {
	if path == "" {
		return false, nil
	}
	if samePath(path, target) {
		return true, nil
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	targetInfo, err := os.Stat(target)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(info, targetInfo), nil
}
