package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hzhq1255/kswitch/internal/library"
)

func TestUnsafeRestoreMembersAreRejectedBeforePreview(t *testing.T) {
	for _, tc := range []struct {
		name     string
		record   record
		member   string
		typeflag byte
		want     string
	}{
		{"traversal", record{"../escape", 3, library.Digest([]byte("abc"))}, "../escape", tar.TypeReg, "invalid path"},
		{"symlink", record{database, 3, library.Digest([]byte("abc"))}, database, tar.TypeSymlink, "invalid member"},
		{"mismatch", record{database, 3, library.Digest([]byte("def"))}, database, tar.TypeReg, "checksum mismatch"},
		{"invalid database", record{database, 3, library.Digest([]byte("abc"))}, database, tar.TypeReg, "invalid SQLite snapshot"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var output bytes.Buffer
			z := gzip.NewWriter(&output)
			w := tar.NewWriter(z)
			m, err := json.Marshal(manifest{Version: version, Files: []record{tc.record}})
			if err != nil {
				t.Fatal(err)
			}
			if err := tarFile(w, manifestName, int64(len(m)), bytes.NewReader(m)); err != nil {
				t.Fatal(err)
			}
			if tc.typeflag == tar.TypeReg {
				if err := tarFile(w, tc.member, 3, strings.NewReader("abc")); err != nil {
					t.Fatal(err)
				}
			} else if err := w.WriteHeader(&tar.Header{Name: tc.member, Mode: 0600, Typeflag: tc.typeflag, Linkname: "../escape"}); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			input := filepath.Join(dir, "archive.tar.gz")
			if err := os.WriteFile(input, output.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			target, err := library.New(filepath.Join(dir, "target"))
			if err != nil {
				t.Fatal(err)
			}
			called := false
			err = Restore(target, input, func(Preview) error {
				called = true
				return nil
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) || called {
				t.Fatalf("restore result: %v, preview called: %t", err, called)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "archive.tar.gz" {
				t.Fatalf("invalid archive left files: %v %v", files, err)
			}
		})
	}
}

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
	input := filepath.Join(dir, "archive.tar.gz")
	if err := Create(source, input); err != nil {
		t.Fatal(err)
	}
	duringPrompt := filepath.Join(target.Root, "user-file")
	err = Restore(target, input, func(Preview) error {
		if err := os.Mkdir(target.Root, 0700); err != nil {
			return err
		}
		return os.WriteFile(duringPrompt, []byte("keep"), 0600)
	})
	if err == nil || !strings.Contains(err.Error(), "existing files") {
		t.Fatalf("restore did not check target again: %v", err)
	}
	if files, err := os.ReadDir(target.Root); err != nil || len(files) != 1 || files[0].Name() != "user-file" {
		t.Fatalf("restore altered target: %v %v", files, err)
	}
}
