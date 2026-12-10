package activation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/library"
	"github.com/hzhq1255/kubenav/internal/managed"
)

type Reference struct {
	Path string
	Err  error
}

type RemovalPreview struct {
	Entry        catalog.Entry
	Path, Server string
	References   []Reference
}

type RemovalPlan interface {
	Preview() RemovalPreview
	Commit() error
}

type removalPlan struct {
	preview     RemovalPreview
	environment activation
	original    catalog.Entry
	checkErr    error
}

func (p removalPlan) Preview() RemovalPreview { return p.preview }

func (w activation) PlanRemoval(id, env string) (RemovalPlan, error) {
	var entry catalog.Entry
	var server string
	err := w.store.InTransaction(func(tx library.Transaction) error {
		var err error
		entry, err = managed.Find(tx, id)
		if err == nil {
			details, _ := managed.Inspect(tx, entry)
			server = details.Server
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	preview := RemovalPreview{
		Entry: entry, Path: w.store.Path(id), Server: server,
	}
	preview.References, err = w.removalReferences(preview.Path, env)
	return removalPlan{preview: preview, environment: w, original: entry, checkErr: err}, err
}

func (p removalPlan) Commit() error {
	if p.checkErr != nil {
		return p.checkErr
	}
	return p.environment.remove(p.original)
}

func (w activation) removalReferences(path, env string) ([]Reference, error) {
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

func (w activation) remove(original catalog.Entry) error {
	return w.defaultLock(func() error {
		return w.store.InTransaction(func(tx library.Transaction) error {
			fresh, err := managed.Find(tx, original.ID)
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
