package backup_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hzhq1255/kubenav/internal/backup"
	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/commands/transfer"
	"github.com/hzhq1255/kubenav/internal/library"
)

func TestRestoreRechecksDestinationAfterConfirmation(t *testing.T) {
	dir := t.TempDir()
	source, err := library.New(filepath.Join(dir, "source"))
	if err != nil {
		t.Fatal(err)
	}
	target, err := library.New(filepath.Join(dir, "target"))
	if err != nil {
		t.Fatal(err)
	}
	const input = "~/archive.tar.gz"
	if path, err := transfer.New(dir, source).Backup(input); err != nil || path != filepath.Join(dir, "archive.tar.gz") {
		t.Fatalf("备份未解析到传入的 home 目录: %q, %v", path, err)
	}
	duringPrompt := filepath.Join(target.Root, "user-file")
	written := make(chan error, 1)
	timedOut := false
	_, err = transfer.New(dir, target).Restore(input, "", func(transfer.RestorePreview) error {
		// 模拟另一个使用同一库锁的写入方，确认回调不能阻塞它。
		go func() {
			written <- target.WithLock(func() error {
				if err := os.Mkdir(target.Root, 0700); err != nil {
					return err
				}
				return os.WriteFile(duringPrompt, []byte("keep"), 0600)
			})
		}()
		select {
		case err := <-written:
			return err
		case <-time.After(2 * time.Second):
			timedOut = true
			return errors.New("restore held library lock during confirmation")
		}
	})
	if timedOut {
		<-written
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "existing files") {
		t.Fatalf("restore did not check target again: %v", err)
	}
	if files, err := os.ReadDir(target.Root); err != nil || len(files) != 1 || files[0].Name() != "user-file" {
		t.Fatalf("restore altered target: %v %v", files, err)
	}
	if data, err := os.ReadFile(duringPrompt); err != nil || string(data) != "keep" {
		t.Fatalf("restore overwrote concurrent write: %v", err)
	}
}

func TestRestorePreservesPreferencesCreatedDuringConfirmation(t *testing.T) {
	dir := t.TempDir()
	source, err := library.New(filepath.Join(dir, "source"))
	if err != nil {
		t.Fatal(err)
	}
	config := []byte("apiVersion: v1\nkind: Config\ncurrent-context: demo\nclusters:\n- name: demo\n  cluster: {server: https://demo.invalid}\ncontexts:\n- name: demo\n  context: {cluster: demo}\n")
	entry := catalog.Entry{ID: strings.Repeat("a", 32), Name: "demo", Context: "demo", Digest: library.Digest(config)}
	if err := source.InTransaction(func(tx library.Transaction) error {
		return tx.Apply([]library.Change{{Entry: entry, Data: config}})
	}); err != nil {
		t.Fatal(err)
	}
	target, err := library.New(filepath.Join(dir, "target"))
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(dir, "archive.tar.gz")
	if err := backup.New().Create(source, input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(target.Root, library.SettingsFilename)
	const preferences = "{\"language\":\"en\",\"custom\":true}\n"
	if _, err := transfer.New(dir, target).Restore(input, "", func(transfer.RestorePreview) error {
		if err := os.Mkdir(target.Root, 0700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(preferences), 0600)
	}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != preferences {
		t.Fatalf("恢复改写了确认期间创建的偏好: %q, %v", data, err)
	}
	if data, err := os.ReadFile(target.Path(entry.ID)); err != nil || string(data) != string(config) {
		t.Fatalf("恢复未安装原配置: %v", err)
	}
}
