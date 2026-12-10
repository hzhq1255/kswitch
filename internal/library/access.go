package library

import "github.com/hzhq1255/kubenav/internal/catalog"

// Transaction 只在库锁回调内有效，不向用例暴露数据库或事务日志。
type Transaction interface {
	List() ([]catalog.Entry, error)
	Read(catalog.Entry) ([]byte, error)
	Apply([]Change) error
}

// SnapshotReader 在同一个库会话内读取归档需要的数据。
type SnapshotReader interface {
	SnapshotInventory() ([]SnapshotEntry, error)
	Snapshot(path string) error
	Read(catalog.Entry) ([]byte, error)
}

type RestoreStage interface {
	Close()
	SnapshotPath() string
	ConfigPath(id string) string
	ReadEntries() ([]catalog.Entry, error)
	Seal([]catalog.Entry) error
	Install() error
}

func (s Store) InTransaction(run func(Transaction) error) error {
	return s.With(func(tx *Session) error { return run(tx) })
}

func (s Store) WithSnapshot(run func(SnapshotReader) error) error {
	return s.With(func(tx *Session) error { return run(tx) })
}
