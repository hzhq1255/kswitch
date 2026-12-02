package workspace

import (
	"github.com/hzhq1255/kswitch/internal/backup"
	"github.com/hzhq1255/kswitch/internal/library"
)

func (w Workspace) Backup(path string) (string, error) {
	path, err := w.Absolute(path)
	if err != nil {
		return "", err
	}
	return path, backup.Create(w.store, path)
}

type RestorePreview struct {
	Target       string
	Count        int
	Dependencies map[string]int
}

func (w Workspace) Restore(path, root string, confirm func(RestorePreview) error) (string, error) {
	path, err := w.Absolute(path)
	if err != nil {
		return "", err
	}
	store := w.store
	if root != "" {
		target, err := w.Absolute(root)
		if err != nil {
			return "", err
		}
		store, err = library.New(target)
		if err != nil {
			return "", err
		}
	}
	err = backup.Restore(store, path, func(preview backup.Preview) error {
		return confirm(RestorePreview{store.Root, preview.Count, preview.Dependencies})
	})
	return store.Root, err
}
