package terminal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hzhq1255/kubenav/internal/backup"
	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/library"
)

func TestBackupRestoreIsolationValidationAndModes(t *testing.T) {
	env := isolate(t)
	path := filepath.Join(env.home, "source")
	put(t, path, config("https://backup.example.invalid", "test-original"))
	invoke(t, "y\n", "import", "--no-edit", "--group", "lab", "--tags", "warm,one", "--description", "backup case", path)
	invoke(t, "", "use", "source")
	if err := env.store.With(func(tx *library.Session) error {
		all, err := tx.List()
		if err != nil {
			return err
		}
		all[0].Probe = catalog.Probe{Time: time.Date(2026, 11, 26, 1, 2, 3, 0, time.UTC), Status: "available", Version: "v1.32.0"}
		return tx.Apply([]library.Change{{Entry: all[0]}})
	}); err != nil {
		t.Fatal(err)
	}
	original := entries(t, env.store)
	originalPath := env.store.Path(original[0].ID)
	originalBytes, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", originalPath)
	global := filepath.Join(env.home, ".kube", "config")
	bundle := filepath.Join(env.home, "snapshot.tar.gz")
	invoke(t, "", "backup", bundle)
	if info, err := os.Stat(bundle); err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unsafe archive permissions: %v %v", info, err)
	}
	existing, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := attempt("", "backup", bundle); err == nil {
		t.Fatal("backup should not overwrite an existing output")
	}
	if data, err := os.ReadFile(bundle); err != nil || !bytes.Equal(data, existing) {
		t.Fatal("preexisting backup changed")
	}
	corrupt := filepath.Join(env.home, "corrupt.tar.gz")
	damaged := bytes.Clone(existing)
	damaged[len(damaged)-7] ^= 0xff // 破坏 tar 条目之后的 gzip CRC 尾部。
	put(t, corrupt, string(damaged))
	cancelled := filepath.Join(env.home, "cancelled")
	if out, err := attempt("n\n", "restore", "--to", cancelled, bundle); !errors.Is(err, errCancelled) ||
		!strings.Contains(out, "Entries: 1") {
		t.Fatalf("restore cancellation: %v\n%s", err, out)
	}
	invalid := filepath.Join(env.home, "invalid")
	if out, err := attempt("y\n", "restore", "--to", invalid, corrupt); err == nil || strings.Contains(out, "Restore preview") {
		t.Fatalf("corrupt archive passed validation: %v\n%s", err, out)
	}
	if _, err := attempt("y\n", "restore", bundle); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("nonempty guard: %v", err)
	}
	if !reflect.DeepEqual(original, entries(t, env.store)) {
		t.Fatal("restore altered the original metadata")
	}
	for _, path := range []string{cancelled, invalid} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unsuccessful restore published a library: %s, %v", path, err)
		}
	}
	unknown := filepath.Join(env.home, "other-data")
	put(t, filepath.Join(unknown, "sentinel"), "keep")
	if _, err := attempt("y\n", "restore", "--to", unknown, bundle); err == nil {
		t.Fatal("restored over unrelated files")
	}
	if contents, err := os.ReadFile(filepath.Join(unknown, "sentinel")); err != nil || string(contents) != "keep" {
		t.Fatal("restore changed unrelated files")
	}
	for _, state := range []string{"absent", "empty-dir", "settings-only", "empty-initialized"} {
		t.Run(state, func(t *testing.T) {
			root := filepath.Join(env.home, state)
			store, err := library.New(root)
			if err != nil {
				t.Fatal(err)
			}
			settingsPath := filepath.Join(root, library.SettingsFilename)
			const preferences = `{"language":"en","keep":"original"}`
			switch state {
			case "empty-dir":
				if err := os.Mkdir(root, 0700); err != nil {
					t.Fatal(err)
				}
			case "settings-only":
				put(t, settingsPath, preferences)
				if _, err := attempt("n\n", "restore", "--to", root, bundle); !errors.Is(err, errCancelled) {
					t.Fatalf("restore to settings-only target did not allow cancellation: %v", err)
				}
				if items, err := os.ReadDir(root); err != nil || len(items) != 1 {
					t.Fatalf("cancelled restore changed settings-only target: %v, %v", items, err)
				}
			case "empty-initialized":
				t.Setenv("KUBENAV_HOME", root)
				invoke(t, "y\n", "import", "--no-edit", path)
				t.Setenv("KUBECONFIG", "")
				invoke(t, "y\n", "rm", "source")
				t.Setenv("KUBECONFIG", originalPath)
				put(t, settingsPath, preferences)
			}
			invoke(t, "y\n", "restore", "--to", root, bundle)
			if state == "settings-only" || state == "empty-initialized" {
				if contents, err := os.ReadFile(settingsPath); err != nil || string(contents) != preferences {
					t.Fatalf("restore rewrote preferences: %q, %v", contents, err)
				}
			} else if _, err := os.Stat(settingsPath); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("restore unexpectedly installed preferences: %v", err)
			}
			restored := entries(t, store)
			if !reflect.DeepEqual(original, restored) {
				t.Fatal("restored ID, metadata or probe history changed")
			}
			restoredPath := store.Path(restored[0].ID)
			if data, err := os.ReadFile(restoredPath); err != nil || !bytes.Equal(data, originalBytes) || restoredPath == originalPath {
				t.Fatal("restored config was not copied with identical bytes to the new library")
			}
			for p, mode := range map[string]os.FileMode{root: 0700, filepath.Dir(restoredPath): 0700, filepath.Join(root, "kswitch.db"): 0600, restoredPath: 0600} {
				if info, err := os.Stat(p); err != nil || info.Mode().Perm() != mode {
					t.Fatalf("unsafe permission on %s: %v %v", p, info, err)
				}
			}
		})
	}
	if value, err := os.Readlink(global); err != nil || value != originalPath || os.Getenv("KUBECONFIG") != originalPath {
		t.Fatal("restore changed the existing default or KUBECONFIG")
	}
	if matches, err := filepath.Glob(filepath.Join(env.home, ".kswitch-restore-*")); err != nil || len(matches) != 0 {
		t.Fatal("restore leaked a staging directory")
	}
}

func TestBackupWaitsForConcurrentRefresh(t *testing.T) {
	env := isolate(t)
	for _, name := range []string{"first", "second"} {
		p := filepath.Join(env.home, name)
		put(t, p, config("https://backup.example.invalid", "test-old-"+name))
		invoke(t, "y\n", "import", "--no-edit", p)
	}
	locked, release := make(chan struct{}), make(chan struct{})
	refreshResult := make(chan error, 1)
	go func() {
		refreshResult <- env.store.With(func(tx *library.Session) error {
			close(locked)
			<-release
			all, err := tx.List()
			if err != nil {
				return err
			}
			var changes []library.Change
			for _, item := range all {
				data, err := tx.Read(item)
				if err != nil {
					return err
				}
				data = bytes.Replace(data, []byte("test-old-"), []byte("test-new-"), 1)
				item.Digest = library.Digest(data)
				changes = append(changes, library.Change{Entry: item, Data: data})
			}
			return tx.Apply(changes)
		})
	}()
	select {
	case <-locked:
	case err := <-refreshResult:
		t.Fatalf("refresh could not lock: %v", err)
	}
	path := filepath.Join(env.home, "working.tar.gz")
	snapshotResult := make(chan error, 1)
	go func() { snapshotResult <- backup.New().Create(env.store, path) }()
	select {
	case err := <-snapshotResult:
		close(release)
		t.Fatalf("backup did not wait for the refresh lock: %v", err)
	case <-time.After(75 * time.Millisecond):
		close(release)
	}
	for _, err := range []error{<-refreshResult, <-snapshotResult} {
		if err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(env.home, "restored")
	invoke(t, "y\n", "restore", "--to", root, path)
	store, err := library.New(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.With(func(tx *library.Session) error {
		restored, err := tx.List()
		if err != nil {
			return err
		}
		if len(restored) != 2 {
			t.Fatal("backup missed refresh entries")
		}
		for _, entry := range restored {
			data, err := tx.Read(entry)
			if err != nil {
				return err
			}
			if !bytes.Contains(data, []byte("test-new-"+entry.Name)) {
				t.Fatal("backup returned a stale or mixed generation")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
