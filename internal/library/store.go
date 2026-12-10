package library

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/hzhq1255/kubenav/internal/catalog"
	_ "github.com/mattn/go-sqlite3"
)

type Change struct {
	Entry  catalog.Entry
	Data   []byte
	Delete bool
}

type Store struct {
	Root string
}

// Session 仅在 With 回调期间有效，且必须串行使用。
type Session struct {
	store Store
	db    *sql.DB
	err   error
}

// SettingsFilename 是默认配置库目录中为用户偏好保留的文件名。
const SettingsFilename = "config.json"

const (
	dbName          = "kswitch.db"
	configDir       = "configs"
	configSuffix    = ".yaml"
	maxConfigBytes  = 16 << 20
	schemaVersion   = 1
	applicationID   = 0x4b535743
	probeTimeFormat = time.RFC3339Nano
	entryColumns    = "id, digest, context, name, group_name, description, tags, source_kind, source_locator, source_path, probe_time, probe_status, probe_version"
	entriesDDL      = `CREATE TABLE entries (
		id TEXT PRIMARY KEY NOT NULL,
		digest TEXT NOT NULL,
		context TEXT NOT NULL,
		name TEXT NOT NULL,
		group_name TEXT NOT NULL,
		description TEXT NOT NULL,
		tags TEXT NOT NULL,
		source_kind TEXT NOT NULL,
		source_locator TEXT NOT NULL,
		source_path TEXT NOT NULL,
		probe_time TEXT NOT NULL,
		probe_status TEXT NOT NULL,
		probe_version TEXT NOT NULL
	) STRICT`
	stateDDL = `CREATE TABLE storage_state (
		singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
		token TEXT NOT NULL
	) STRICT`
)

func New(root string) (Store, error) {
	if root == "" {
		return Store{}, errors.New("library root is empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return Store{}, err
	}
	parent := filepath.Dir(abs)
	if abs == parent {
		return Store{}, errors.New("filesystem root cannot be the library")
	}
	// 先解析已有父目录，再确定锁文件路径。配置库目录本身不能是软链接。
	for candidate := parent; ; candidate = filepath.Dir(candidate) {
		resolved, err := filepath.EvalSymlinks(candidate)
		if err == nil {
			suffix, err := filepath.Rel(candidate, abs)
			if err != nil {
				return Store{}, err
			}
			return Store{Root: filepath.Join(resolved, suffix)}, nil
		}
		if !errors.Is(err, os.ErrNotExist) || candidate == filepath.Dir(candidate) {
			return Store{}, err
		}
	}
}

func (s Store) Path(id string) string {
	if !catalog.ValidID(id) {
		return ""
	}
	return filepath.Join(s.Root, configDir, id+configSuffix)
}

func (s Store) RootPath() string { return s.Root }

// IDForPath 从已解析的绝对路径识别受管条目，不读取文件。
func (s Store) IDForPath(path string) string {
	if !filepath.IsAbs(path) {
		return ""
	}
	id, ok := strings.CutSuffix(filepath.Base(path), configSuffix)
	if !ok || s.Path(id) != path {
		return ""
	}
	return id
}

// WithLock 持有库锁但不打开数据库，供与库目录发布互斥的操作使用。
func (s Store) WithLock(fn func() error) error {
	return s.withLock(func(Store) error { return fn() })
}

func (s Store) withLock(fn func(Store) error) error {
	s, err := New(s.Root)
	if err != nil {
		return err
	}
	parent := filepath.Dir(s.Root)
	if err := makeParents(parent); err != nil {
		return err
	}
	return Lock(s.Root+".lock", func() error { return fn(s) })
}

func (s Store) With(fn func(*Session) error) error {
	return s.withLock(func(s Store) error {
		tx := &Session{store: s}
		defer func() {
			tx.err = errors.New("library session is closed")
			if tx.db != nil {
				_ = tx.db.Close()
			}
		}()
		if err := tx.open(); err != nil {
			return err
		}
		return fn(tx)
	})
}

// Lock 在 fn 执行期间持有排他建议锁。锁文件会保留，让等待者和后续调用始终锁定同一个 inode。
func Lock(path string, fn func() error) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := checkOpenPrivateFile(file); err != nil {
		return fmt.Errorf("invalid lock file: %w", err)
	}
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	return fn()
}

func (tx *Session) open() error {
	if err := privateDir(tx.store.Root); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	path := filepath.Join(tx.store.Root, dbName)
	if err := privateFile(path); errors.Is(err, os.ErrNotExist) {
		for _, name := range []string{transactionDir, retiredDir} {
			if _, err := os.Lstat(filepath.Join(tx.store.Root, name)); !errors.Is(err, os.ErrNotExist) {
				if err != nil {
					return err
				}
				return errors.New("library database is missing with a pending transaction")
			}
		}
		configs := filepath.Join(tx.store.Root, configDir)
		if err := privateDir(configs); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		files, err := os.ReadDir(configs)
		if err != nil {
			return err
		}
		if len(files) != 0 {
			return errors.New("library database is missing with existing configs")
		}
		return nil
	} else if err != nil {
		return err
	}
	if err := privateDir(filepath.Join(tx.store.Root, configDir)); err != nil {
		return err
	}
	db, err := openDB(path, "rw")
	if err != nil {
		return err
	}
	tx.db = db
	if err := checkSchema(db); err != nil {
		return err
	}
	_, err = tx.recover("")
	return err
}

func (tx *Session) initialize() error {
	root := tx.store.Root
	if err := makePrivateDir(root); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(root)); err != nil {
		return err
	}
	if err := makePrivateDir(filepath.Join(root, configDir)); err != nil {
		return err
	}
	// 在临时位置初始化完整数据库，避免建表过程中崩溃后留下空库或只初始化了一半的库。
	scratch := filepath.Join(root, ".kswitch.db.init")
	for _, path := range []string{scratch, scratch + "-journal"} {
		if err := removeFile(path); err != nil {
			return err
		}
	}
	defer os.Remove(scratch)
	if err := createPrivateFile(scratch, nil); err != nil {
		return err
	}
	db, err := openDB(scratch, "rw")
	if err != nil {
		return err
	}
	initErr := initSchema(db)
	if err := errors.Join(initErr, db.Close()); err != nil {
		return err
	}
	path := filepath.Join(root, dbName)
	if err := os.Rename(scratch, path); err != nil {
		return err
	}
	if err := syncDir(root); err != nil {
		return err
	}
	tx.db, err = openDB(path, "rw")
	return err
}

func openDB(path, mode string) (*sql.DB, error) {
	dsn := ":memory:"
	if path != "" {
		params := url.Values{"mode": {mode}}
		if mode == "ro" {
			params.Set("immutable", "1")
			params.Set("_query_only", "1")
		} else {
			params.Set("_journal_mode", "DELETE")
			params.Set("_synchronous", "EXTRA")
		}
		u := url.URL{Scheme: "file", Path: path, RawQuery: params.Encode()}
		dsn = u.String()
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA trusted_schema = OFF"); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func initSchema(db *sql.DB) error {
	sqlTx, err := db.Begin()
	if err != nil {
		return err
	}
	defer sqlTx.Rollback()
	for _, stmt := range []string{
		entriesDDL,
		stateDDL,
		"INSERT INTO storage_state VALUES (1, '')",
		fmt.Sprintf("PRAGMA application_id = %d", applicationID),
		fmt.Sprintf("PRAGMA user_version = %d", schemaVersion),
	} {
		if _, err := sqlTx.Exec(stmt); err != nil {
			return err
		}
	}
	return sqlTx.Commit()
}

func checkSchema(db *sql.DB) error {
	var app, version int
	if err := db.QueryRow("PRAGMA application_id").Scan(&app); err != nil {
		return err
	}
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if app != applicationID || version != schemaVersion {
		return errors.New("unsupported library database format or version")
	}
	expected := map[string]struct {
		kind, table string
		ddl         sql.NullString
	}{
		"entries":                    {"table", "entries", sql.NullString{String: entriesDDL, Valid: true}},
		"storage_state":              {"table", "storage_state", sql.NullString{String: stateDDL, Valid: true}},
		"sqlite_autoindex_entries_1": {"index", "entries", sql.NullString{}},
	}
	rows, err := db.Query("SELECT type, name, tbl_name, sql FROM sqlite_schema")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, name, table string
		var ddl sql.NullString
		if err := rows.Scan(&kind, &name, &table, &ddl); err != nil {
			return errors.New("invalid library schema")
		}
		if want, ok := expected[name]; !ok || kind != want.kind || table != want.table || ddl != want.ddl {
			return errors.New("invalid library schema")
		}
		delete(expected, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(expected) != 0 {
		return errors.New("incomplete library schema")
	}
	return nil
}

func (tx *Session) List() ([]catalog.Entry, error) {
	if tx.err != nil {
		return nil, tx.err
	}
	if tx.db == nil {
		return nil, nil
	}
	return listEntries(tx.db)
}

func listEntries(db *sql.DB) ([]catalog.Entry, error) {
	rows, err := db.Query("SELECT " + entryColumns + " FROM entries ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []catalog.Entry
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

type rowScanner interface {
	Scan(...any) error
}

func scanEntry(row rowScanner) (catalog.Entry, error) {
	var e catalog.Entry
	var tags, probeTime string
	if err := row.Scan(&e.ID, &e.Digest, &e.Context, &e.Name, &e.Group, &e.Description, &tags, &e.Source.Kind, &e.Source.Locator, &e.Source.Path, &probeTime, &e.Probe.Status, &e.Probe.Version); err != nil {
		return catalog.Entry{}, err
	}
	var values []*string
	if err := json.Unmarshal([]byte(tags), &values); err != nil || values == nil || !utf8.ValidString(tags) {
		return catalog.Entry{}, errors.New("invalid library tags")
	}
	for _, value := range values {
		if value == nil {
			return catalog.Entry{}, errors.New("invalid library tag")
		}
		e.Tags = append(e.Tags, *value)
	}
	if probeTime != "" {
		t, err := time.Parse(probeTimeFormat, probeTime)
		if err != nil || t.IsZero() || t.UTC().Format(probeTimeFormat) != probeTime {
			return catalog.Entry{}, errors.New("invalid library probe time")
		}
		e.Probe.Time = t
	}
	return e, e.Validate()
}

func (tx *Session) Read(e catalog.Entry) ([]byte, error) {
	if tx.err != nil {
		return nil, tx.err
	}
	path := tx.store.Path(e.ID)
	if path == "" || !catalog.ValidDigest(e.Digest) {
		return nil, errors.New("invalid entry ID or digest")
	}
	if tx.db == nil {
		return nil, errors.New("library does not exist")
	}
	return readConfig(path, e.Digest)
}

func readConfig(path, digest string) ([]byte, error) {
	data, err := readPrivateConfig(path)
	if err != nil {
		return nil, err
	}
	if Digest(data) != digest {
		return nil, errors.New("managed config digest mismatch")
	}
	return data, nil
}

func readPrivateConfig(path string) ([]byte, error) {
	file, err := os.OpenFile(path, syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if err := checkOpenPrivateFile(file); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxConfigBytes {
		return nil, errors.New("managed config exceeds 16 MiB")
	}
	return data, nil
}

func (tx *Session) Snapshot(path string) error {
	if tx.err != nil {
		return tx.err
	}
	if path == "" {
		return errors.New("snapshot path is empty")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	db := tx.db
	if db == nil {
		db, err = openDB("", "")
		if err != nil {
			return err
		}
		defer db.Close()
		if err := initSchema(db); err != nil {
			return err
		}
	}
	if err := createPrivateFile(path, nil); err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(path)
		}
	}()
	if _, err := db.Exec("VACUUM INTO ?", path); err != nil {
		return err
	}
	if err := syncPath(path); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		return err
	}
	ok = true
	return nil
}

func ReadSnapshot(path string) ([]catalog.Entry, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("snapshot must be a regular file")
	}
	db, err := openDB(path, "ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := checkSchema(db); err != nil {
		return nil, err
	}
	var integrity string
	if err := db.QueryRow("PRAGMA integrity_check(1)").Scan(&integrity); err != nil || integrity != "ok" {
		return nil, errors.New("invalid library snapshot integrity")
	}
	if _, err := databaseToken(db); err != nil {
		return nil, err
	}
	return listEntries(db)
}

func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func privateFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode() != 0600 {
		return errors.New("library file must be regular and mode 0600")
	}
	return nil
}

func checkOpenPrivateFile(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Mode() != 0600 {
		return errors.New("library file must be regular and mode 0600")
	}
	return nil
}

func privateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode() != os.ModeDir|0700 {
		return errors.New("library directory must be a real directory and mode 0700")
	}
	return nil
}

func makePrivateDir(path string) error {
	if err := os.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return privateDir(path)
}

func makeParents(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := makeParents(filepath.Dir(path)); err != nil {
		return err
	}
	if err := makePrivateDir(path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func createPrivateFile(path string, contents []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if err = file.Chmod(0600); err == nil {
		if _, err = file.Write(contents); err == nil {
			err = file.Sync()
		}
	}
	if err := errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

func syncPath(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

func syncDir(path string) error {
	return syncPath(path)
}

func removeFile(path string) error {
	if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
