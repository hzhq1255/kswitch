package transfer

import (
	"github.com/hzhq1255/kswitch/internal/backup"
	"github.com/hzhq1255/kswitch/internal/library"
	"github.com/hzhq1255/kswitch/internal/localfs"
)

type Backup interface {
	Backup(path string) (string, error)
}

type Restore interface {
	Restore(path, root string, confirm func(RestorePreview) error) (string, error)
}

type Transfer interface {
	Backup
	Restore
}

type recoveryStore interface {
	backup.SnapshotSource
	CheckRestoreTarget() error
	NewRestoreStage() (library.RestoreStage, error)
	RootPath() string
}

type useCase struct {
	home    string
	store   recoveryStore
	archive backup.Archive
}

func New(home string, store recoveryStore) Transfer {
	return useCase{home: home, store: store, archive: backup.New()}
}

func (u useCase) Backup(path string) (string, error) {
	path, err := localfs.Absolute(u.home, path)
	if err != nil {
		return "", err
	}
	return path, u.archive.Create(u.store, path)
}

type RestorePreview struct {
	Target       string
	Count        int
	Dependencies map[string]int
}

func (u useCase) Restore(path, root string, confirm func(RestorePreview) error) (string, error) {
	path, err := localfs.Absolute(u.home, path)
	if err != nil {
		return "", err
	}
	store := u.store
	if root != "" {
		target, err := localfs.Absolute(u.home, root)
		if err != nil {
			return "", err
		}
		store, err = library.New(target)
		if err != nil {
			return "", err
		}
	}
	stage, err := store.NewRestoreStage()
	if err != nil {
		return store.RootPath(), err
	}
	defer stage.Close()
	preview, err := u.archive.PrepareRestore(path, stage)
	if err != nil {
		return store.RootPath(), err
	}
	if err := store.CheckRestoreTarget(); err != nil {
		return store.RootPath(), err
	}
	// 确认期间不持库锁；发布时重新检查目标。
	if err := confirm(RestorePreview{store.RootPath(), preview.Count, preview.Dependencies}); err != nil {
		return store.RootPath(), err
	}
	return store.RootPath(), stage.Install()
}
