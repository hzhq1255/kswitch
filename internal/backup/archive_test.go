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

	"github.com/hzhq1255/kubenav/internal/library"
)

func TestUnsafeRestoreMembersAreRejectedBeforePreview(t *testing.T) {
	for _, tc := range []struct {
		name     string
		record   record
		member   string
		typeflag byte
		mode     os.FileMode
		want     string
	}{
		{"traversal", record{"../escape", 3, library.Digest([]byte("abc"))}, "../escape", tar.TypeReg, 0600, "invalid path"},
		{"symlink", record{database, 3, library.Digest([]byte("abc"))}, database, tar.TypeSymlink, 0600, "invalid member"},
		{"mismatch", record{database, 3, library.Digest([]byte("def"))}, database, tar.TypeReg, 0600, "checksum mismatch"},
		{"invalid database", record{database, 3, library.Digest([]byte("abc"))}, database, tar.TypeReg, 0600, "invalid SQLite snapshot"},
		{"public archive", record{database, 3, library.Digest([]byte("abc"))}, database, tar.TypeReg, 0644, "regular private file"},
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
			if err := os.Chmod(input, tc.mode); err != nil {
				t.Fatal(err)
			}
			target, err := library.New(filepath.Join(dir, "target"))
			if err != nil {
				t.Fatal(err)
			}
			stage, err := target.NewRestoreStage()
			if err != nil {
				t.Fatal(err)
			}
			preview, err := New().PrepareRestore(input, stage)
			stage.Close()
			if err == nil || !strings.Contains(err.Error(), tc.want) || preview.Dependencies != nil {
				t.Fatalf("restore result: %v, preview: %+v", err, preview)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != "archive.tar.gz" {
				t.Fatalf("invalid archive left files: %v %v", files, err)
			}
		})
	}
}
