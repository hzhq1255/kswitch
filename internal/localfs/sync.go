package localfs

import (
	"os"
	"syscall"
)

// SyncDirectory 持久化目录项的变更。
func SyncDirectory(path string) error {
	dir, err := os.OpenFile(path, syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
