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
	"strings"
	"syscall"

	"github.com/hzhq1255/kubenav/internal/catalog"
	"github.com/hzhq1255/kubenav/internal/kube"
	"github.com/hzhq1255/kubenav/internal/library"
	"github.com/hzhq1255/kubenav/internal/localfs"
)

const (
	// 成员名属于 v1 归档格式，不随活动库布局变更。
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

type SnapshotSource interface {
	WithSnapshot(func(library.SnapshotReader) error) error
}

type RestoreDestination interface {
	SnapshotPath() string
	ConfigPath(id string) string
	ReadEntries() ([]catalog.Entry, error)
	Seal([]catalog.Entry) error
}

type Archive interface {
	Create(SnapshotSource, string) error
	PrepareRestore(string, RestoreDestination) (Preview, error)
}

type v1Archive struct{}

func New() Archive { return v1Archive{} }

func (v1Archive) Create(store SnapshotSource, output string) error {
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
	err = store.WithSnapshot(func(tx library.SnapshotReader) error {
		return writeSnapshot(tx, stage, t)
	})
	if err := errors.Join(err, t.Close(), g.Close(), file.Sync(), file.Close()); err != nil {
		return err
	}
	// 将完整文件硬链接到目标路径。如果初检之后有其他进程创建了目标，操作会失败且不会覆盖它。
	if err := os.Link(temp, output); err != nil {
		return err
	}
	return localfs.SyncDirectory(parent)
}

func writeSnapshot(tx library.SnapshotReader, stage string, w *tar.Writer) error {
	entries, err := tx.SnapshotInventory()
	if err != nil {
		return err
	}
	dbPath := filepath.Join(stage, "snapshot")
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
	for _, item := range entries {
		description.Files = append(description.Files, record{nameFor(item.ID), item.Size, item.Digest})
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
		data, err := tx.Read(entry.Entry)
		if err != nil {
			return err
		}
		if _, err := kube.InspectManaged(data, entry.Context); err != nil {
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

func unpack(input string, stage RestoreDestination) (map[string]record, error) {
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
		output := stage.SnapshotPath()
		if rec.Path != database {
			// fileRecords 已验证成员名；只将 ID 交给 library 映射到实际布局。
			id := strings.TrimSuffix(strings.TrimPrefix(rec.Path, configs+"/"), ".yaml")
			output = stage.ConfigPath(id)
		}
		if err := unpackMember(reader, output, rec.Hash); err != nil {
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

// PrepareRestore 解包并验证归档，返回可供确认的摘要，但不检查或修改目标库。
func (v1Archive) PrepareRestore(input string, stage RestoreDestination) (Preview, error) {
	expected, err := unpack(input, stage)
	if err != nil {
		return Preview{}, err
	}
	entries, err := stage.ReadEntries()
	if err != nil {
		return Preview{}, fmt.Errorf("invalid SQLite snapshot: %w", err)
	}
	preview := Preview{Count: len(entries), Dependencies: make(map[string]int)}
	if len(entries)+1 != len(expected) {
		return Preview{}, errors.New("snapshot entries and credential files do not match")
	}
	for _, item := range entries {
		name := nameFor(item.ID)
		if rec, exists := expected[name]; !exists || rec.Hash != item.Digest {
			return Preview{}, errors.New("snapshot entry and credential checksum do not match")
		}
		data, err := kube.ReadFile(stage.ConfigPath(item.ID))
		if err != nil {
			return Preview{}, err
		}
		detail, err := kube.InspectManaged(data, item.Context)
		if err != nil {
			return Preview{}, errors.New("snapshot entry has an invalid kubeconfig")
		}
		for _, dependency := range detail.Dependencies {
			preview.Dependencies[dependency]++
		}
	}
	if err := stage.Seal(entries); err != nil {
		return Preview{}, err
	}
	return preview, nil
}
