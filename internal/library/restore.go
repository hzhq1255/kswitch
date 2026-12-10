package library

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"golang.org/x/sys/unix"
)

type SnapshotEntry struct {
	catalog.Entry
	Size int64
}

// SnapshotInventory 核对活动库的目录记录和受管文件，并返回归档需要的文件大小。
func (tx *Session) SnapshotInventory() ([]SnapshotEntry, error) {
	entries, err := tx.List()
	if err != nil {
		return nil, err
	}
	return tx.store.configInventory(entries)
}

func (s Store) configInventory(entries []catalog.Entry) ([]SnapshotEntry, error) {
	files, err := os.ReadDir(filepath.Join(s.Root, configDir))
	if errors.Is(err, os.ErrNotExist) && len(entries) == 0 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	mismatch := errors.New("directory entries and credential files do not match")
	if len(entries) != len(files) {
		return nil, mismatch
	}
	index := make(map[string]int, len(entries))
	for i, entry := range entries {
		index[filepath.Base(s.Path(entry.ID))] = i
	}
	inventory := make([]SnapshotEntry, len(entries))
	for _, file := range files {
		i, ok := index[file.Name()]
		if !ok {
			return nil, mismatch
		}
		info, err := file.Info()
		if err != nil {
			return nil, err
		}
		if info.Mode() != 0600 {
			return nil, errors.New("library file must be regular and mode 0600")
		}
		inventory[i] = SnapshotEntry{Entry: entries[i], Size: info.Size()}
	}
	return inventory, nil
}

// RestoreStage 是目标库旁的私有暂存目录；归档名称由调用方映射到对应文件。
type restoreStage struct {
	target  Store
	staging Store
	entries []catalog.Entry
	sealed  bool
}

func (s Store) NewRestoreStage() (RestoreStage, error) {
	s, err := New(s.Root)
	if err != nil {
		return nil, err
	}
	parent := filepath.Dir(s.Root)
	if err := makeParents(parent); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp(parent, ".kswitch-restore-")
	if err != nil {
		return nil, err
	}
	if err := makePrivateDir(filepath.Join(root, configDir)); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	return &restoreStage{target: s, staging: Store{Root: root}}, nil
}

func (stage *restoreStage) Close() {
	_ = os.RemoveAll(stage.staging.Root)
}

func (stage *restoreStage) SnapshotPath() string {
	return filepath.Join(stage.staging.Root, dbName)
}

func (stage *restoreStage) ConfigPath(id string) string {
	return stage.staging.Path(id)
}

func (stage *restoreStage) ReadEntries() ([]catalog.Entry, error) {
	return ReadSnapshot(stage.SnapshotPath())
}

// Seal 核对暂存布局并持久化目录。调用方须先验证归档和 kubeconfig 内容。
func (stage *restoreStage) Seal(entries []catalog.Entry) error {
	if err := privateDir(stage.staging.Root); err != nil {
		return err
	}
	configs := filepath.Join(stage.staging.Root, configDir)
	if err := privateDir(configs); err != nil {
		return err
	}
	if err := privateFile(stage.SnapshotPath()); err != nil {
		return err
	}
	if _, err := stage.staging.configInventory(entries); err != nil {
		return err
	}
	if err := syncDir(configs); err != nil {
		return err
	}
	if err := syncDir(stage.staging.Root); err != nil {
		return err
	}
	stage.entries = entries
	stage.sealed = true
	return nil
}

func (s Store) CheckRestoreTarget() error {
	return s.With(func(tx *Session) error {
		_, err := tx.restoreTargetInPlace()
		return err
	})
}

// Install 在库锁内重新判断目标是否为空，并选择原子目录发布或已有库的文件事务。
func (stage *restoreStage) Install() error {
	if !stage.sealed {
		return errors.New("restore stage is not sealed")
	}
	return stage.target.With(func(tx *Session) error {
		inPlace, err := tx.restoreTargetInPlace()
		if err != nil {
			return err
		}
		if inPlace {
			changes := make([]Change, 0, len(stage.entries))
			for _, entry := range stage.entries {
				data, err := readConfig(stage.ConfigPath(entry.ID), entry.Digest)
				if err != nil {
					return err
				}
				changes = append(changes, Change{Entry: entry, Data: data})
			}
			return tx.Apply(changes)
		}
		// 原生目录重命名可以替换空目录，但会拒绝覆盖非空目录。
		target := tx.store.Root
		if err := unix.Renameat(unix.AT_FDCWD, stage.staging.Root, unix.AT_FDCWD, target); err != nil {
			return err
		}
		return syncDir(filepath.Dir(target))
	})
}

func (tx *Session) restoreTargetInPlace() (bool, error) {
	entries, err := tx.List()
	if err != nil {
		return false, err
	}
	if len(entries) != 0 {
		return false, errors.New("restore target library is not empty")
	}
	files, err := os.ReadDir(tx.store.Root)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(files) == 0) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for i, file := range files {
		if file.Name() == SettingsFilename && file.Type().IsRegular() {
			// 即使数据库尚未创建，也要通过原目录内的事务保留用户设置。
			if len(files) == 1 {
				return true, nil
			}
			files = slices.Delete(files, i, i+1)
			break
		}
	}
	if len(files) != 2 || files[0].Name() != configDir || !files[0].IsDir() || files[1].Name() != dbName || !files[1].Type().IsRegular() {
		return false, errors.New("restore target directory contains existing files")
	}
	if _, err := tx.store.configInventory(nil); err != nil {
		return false, err
	}
	return true, nil
}
