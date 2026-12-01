package backup

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/hzhq1255/kswitch/internal/kube"
	"github.com/hzhq1255/kswitch/internal/library"
	"golang.org/x/sys/unix"
)

const (
	database     = "kswitch.db"
	configs      = "configs"
	manifestName = "manifest.json"
	version      = 1
	maxManifest  = 4 << 20
	maxContents  = 512 << 20
)

type record struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Hash string `json:"sha256"`
}

type manifest struct {
	Version int      `json:"version"`
	Files   []record `json:"files"`
}

type Preview struct {
	Count        int
	Dependencies map[string]int
}

var configName = regexp.MustCompile(`^configs/[a-f0-9]{32}\.yaml$`)
var hashName = regexp.MustCompile(`^[a-f0-9]{64}$`)

func nameFor(id string) string { return configs + "/" + id + ".yaml" }

func Create(store library.Store, output string) error {
	parent := filepath.Dir(output)
	if _, err := os.Lstat(output); err == nil {
		return errors.New("backup output already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".kswitch-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	temp := filepath.Join(stage, "archive")
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	g := gzip.NewWriter(file)
	t := tar.NewWriter(g)
	err = store.With(func(tx *library.Session) error {
		return writeSnapshot(store, tx, stage, t)
	})
	if err := errors.Join(err, t.Close(), g.Close(), file.Sync(), file.Close()); err != nil {
		return err
	}
	// Linking a finished regular file into place fails atomically if the
	// destination was created by someone else after the preflight.
	if err := os.Link(temp, output); err != nil {
		return err
	}
	return syncDir(parent)
}

func writeSnapshot(store library.Store, tx *library.Session, stage string, w *tar.Writer) error {
	entries, err := tx.List()
	if err != nil {
		return err
	}
	dbPath := filepath.Join(stage, database)
	if err := tx.Snapshot(dbPath); err != nil {
		return err
	}
	db, err := os.Open(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, io.LimitReader(db, maxContents+1))
	if err != nil {
		return err
	}
	description := manifest{Version: version, Files: []record{{database, size, hex.EncodeToString(digest.Sum(nil))}}}
	if _, err := db.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := configInventory(store, entries); err != nil {
		return err
	}
	for _, item := range entries {
		stat, err := os.Lstat(store.Path(item.ID))
		if err != nil {
			return err
		}
		description.Files = append(description.Files, record{nameFor(item.ID), stat.Size(), item.Digest})
	}
	if _, err := fileRecords(description); err != nil {
		return err
	}
	metadata, err := json.Marshal(description)
	if err != nil {
		return err
	}
	if len(metadata) > maxManifest {
		return errors.New("backup manifest exceeds 4 MiB")
	}
	if err := tarFile(w, manifestName, int64(len(metadata)), bytes.NewReader(metadata)); err != nil {
		return err
	}
	if err := tarFile(w, database, size, db); err != nil {
		return err
	}
	for i, entry := range entries {
		data, err := tx.Read(entry)
		if err != nil {
			return err
		}
		details, err := kube.Managed(data)
		if err != nil || details.Context != entry.Context {
			return errors.New("directory entry has an invalid kubeconfig")
		}
		rec := description.Files[i+1]
		if int64(len(data)) != rec.Size {
			return errors.New("config changed during backup")
		}
		if err := tarFile(w, rec.Path, rec.Size, bytes.NewReader(data)); err != nil {
			return err
		}
	}
	return nil
}

func configInventory(store library.Store, entries []library.Entry) error {
	files, err := os.ReadDir(filepath.Join(store.Root, configs))
	if errors.Is(err, os.ErrNotExist) && len(entries) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, item := range entries {
		names = append(names, filepath.Base(store.Path(item.ID)))
	}
	slices.Sort(names)
	if len(names) != len(files) {
		return errors.New("directory entries and credential files do not match")
	}
	for i, file := range files {
		if file.Name() != names[i] {
			return errors.New("directory entries and credential files do not match")
		}
	}
	return nil
}

func tarFile(archive *tar.Writer, name string, size int64, source io.Reader) error {
	if err := archive.WriteHeader(&tar.Header{Name: name, Size: size, Mode: 0600, Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}); err != nil {
		return err
	}
	n, err := io.Copy(archive, source)
	if err != nil {
		return err
	}
	if n != size {
		return errors.New("unexpected file size while writing backup")
	}
	return nil
}

func fileRecords(description manifest) (map[string]record, error) {
	if description.Version != version {
		return nil, errors.New("unsupported backup format version")
	}
	expected := make(map[string]record, len(description.Files))
	var total int64
	for _, file := range description.Files {
		if (file.Path != database && !configName.MatchString(file.Path)) || !hashName.MatchString(file.Hash) {
			return nil, errors.New("backup manifest contains an invalid path or checksum")
		}
		if _, exists := expected[file.Path]; exists {
			return nil, errors.New("backup manifest contains duplicate paths")
		}
		if file.Size <= 0 || file.Size > maxContents-total || (file.Path != database && file.Size > kube.MaxConfigBytes) {
			return nil, errors.New("invalid file size or backup exceeds 512 MiB")
		}
		total += file.Size
		expected[file.Path] = file
	}
	if _, exists := expected[database]; !exists {
		return nil, errors.New("backup has no SQLite snapshot")
	}
	return expected, nil
}

func unpack(input, stage string) (map[string]record, error) {
	file, err := os.OpenFile(input, syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0077 != 0 {
		return nil, errors.New("backup must be a regular private file (use chmod 600)")
	}
	if stat.Size() > maxContents+2*maxManifest {
		return nil, errors.New("compressed backup exceeds size limit")
	}
	raw := bufio.NewReader(file)
	stream, err := gzip.NewReader(raw)
	if err != nil {
		return nil, errors.New("invalid gzip backup")
	}
	stream.Multistream(false)
	defer stream.Close()
	reader := tar.NewReader(stream)
	header, err := reader.Next()
	if err != nil || !plainFile(header) || header.Name != manifestName || header.Size > maxManifest {
		return nil, errors.New("missing or invalid backup manifest")
	}
	var description manifest
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&description); err != nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid backup manifest")
	}
	expected, err := fileRecords(description)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(expected))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil || !plainFile(header) {
			return nil, errors.New("invalid member in backup archive")
		}
		rec, exists := expected[header.Name]
		if !exists || seen[header.Name] || rec.Size != header.Size {
			return nil, errors.New("backup member is unexpected, duplicated or has the wrong size")
		}
		if err := unpackMember(reader, filepath.Join(stage, filepath.FromSlash(rec.Path)), rec.Hash); err != nil {
			return nil, err
		}
		seen[header.Name] = true
	}
	if len(seen) != len(expected) {
		return nil, errors.New("backup is missing files")
	}
	if _, err := io.CopyN(io.Discard, stream, 1); err != io.EOF {
		return nil, errors.New("invalid gzip checksum or trailing archive content")
	}
	if _, err := raw.Peek(1); err != io.EOF {
		return nil, errors.New("trailing data after gzip backup")
	}
	return expected, nil
}

func plainFile(header *tar.Header) bool {
	return header != nil && header.Typeflag == tar.TypeReg && header.Linkname == "" && len(header.PAXRecords) == 0
}

func unpackMember(reader io.Reader, output, checksum string) error {
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	digest := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, digest), reader)
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(digest.Sum(nil)) != checksum {
		return errors.New("backup member checksum mismatch")
	}
	return nil
}

func Restore(store library.Store, input string, confirm func(Preview) error) error {
	parent := filepath.Dir(store.Root)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".kswitch-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.Mkdir(filepath.Join(stage, configs), 0700); err != nil {
		return err
	}
	expected, err := unpack(input, stage)
	if err != nil {
		return err
	}
	entries, err := library.ReadSnapshot(filepath.Join(stage, database))
	if err != nil {
		return fmt.Errorf("invalid SQLite snapshot: %w", err)
	}
	preview := Preview{Count: len(entries), Dependencies: make(map[string]int)}
	if len(entries)+1 != len(expected) {
		return errors.New("snapshot entries and credential files do not match")
	}
	for _, item := range entries {
		name := nameFor(item.ID)
		if rec, exists := expected[name]; !exists || rec.Hash != item.Digest {
			return errors.New("snapshot entry and credential checksum do not match")
		}
		data, err := kube.ReadFile(filepath.Join(stage, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		detail, err := kube.Managed(data)
		if err != nil || detail.Context != item.Context {
			return errors.New("snapshot entry has an invalid kubeconfig")
		}
		for _, dependency := range detail.Dependencies {
			preview.Dependencies[dependency]++
		}
	}
	if err := syncDir(filepath.Join(stage, configs)); err != nil {
		return err
	}
	if err := syncDir(stage); err != nil {
		return err
	}
	if err := store.With(func(tx *library.Session) error {
		_, err := emptyTarget(store, tx)
		return err
	}); err != nil {
		return err
	}
	if err := confirm(preview); err != nil {
		return err
	}
	return store.With(func(tx *library.Session) error {
		initialized, err := emptyTarget(store, tx)
		if err != nil {
			return err
		}
		if initialized {
			var changes []library.Change
			for _, entry := range entries {
				data, err := kube.ReadFile(filepath.Join(stage, filepath.FromSlash(nameFor(entry.ID))))
				if err != nil {
					return err
				}
				changes = append(changes, library.Change{Entry: entry, Data: data})
			}
			return tx.Apply(changes)
		}
		// Native directory rename refuses a non-empty destination and
		// installs every file together, even for a precreated empty target.
		if err := unix.Renameat(unix.AT_FDCWD, stage, unix.AT_FDCWD, store.Root); err != nil {
			return err
		}
		return syncDir(parent)
	})
}

func emptyTarget(store library.Store, tx *library.Session) (initialized bool, err error) {
	entries, err := tx.List()
	if err != nil {
		return false, err
	}
	if len(entries) != 0 {
		return false, errors.New("restore target library is not empty")
	}
	files, err := os.ReadDir(store.Root)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(files) == 0) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for i, file := range files {
		if file.Name() == library.SettingsFilename && file.Type().IsRegular() {
			// Restore the library transactionally in place so the user's
			// settings survive even when the database has never been created.
			if len(files) == 1 {
				return true, nil
			}
			files = slices.Delete(files, i, i+1)
			break
		}
	}
	if len(files) != 2 || files[0].Name() != configs || !files[0].IsDir() || files[1].Name() != database || !files[1].Type().IsRegular() {
		return false, errors.New("restore target directory contains existing files")
	}
	if err := configInventory(store, nil); err != nil {
		return false, err
	}
	return true, nil
}

func syncDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
