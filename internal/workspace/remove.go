package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hzhq1255/kswitch/internal/catalog"
	"github.com/hzhq1255/kswitch/internal/library"
)

type Reference struct {
	Path string
	Err  error
}

func (w Workspace) PreviewRemoval(id, env string) ([]Reference, error) {
	path := w.store.Path(id)
	global, err := references(w.defaultPath(), path)
	if err != nil {
		return nil, err
	}
	if global {
		return nil, errors.New("this entry is the global default; switch it before deleting")
	}
	var result []Reference
	for _, source := range filepath.SplitList(env) {
		found, err := references(source, path)
		if found || err != nil {
			result = append(result, Reference{source, err})
		}
	}
	return result, nil
}

func (w Workspace) Remove(original catalog.Entry) error {
	return w.defaultLock(func() error {
		return w.store.With(func(tx *library.Session) error {
			fresh, err := find(tx, original.ID)
			if err != nil {
				return err
			}
			if fresh.Name != original.Name || fresh.Digest != original.Digest {
				return errors.New("entry changed after preview; re-run rm")
			}
			global, err := references(w.defaultPath(), w.store.Path(original.ID))
			if err != nil {
				return err
			}
			if global {
				return errors.New("this entry became the global default; switch it before deleting")
			}
			if err := syncDefault(w.defaultPath()); err != nil {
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
