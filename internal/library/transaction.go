package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hzhq1255/kswitch/internal/catalog"
)

const (
	transactionDir = ".transaction"
	retiredDir     = ".transaction-retired"
	manifestName   = "manifest.json"
)

// Old 和 New 用于校验不可变的暂存文件；摘要为空表示对应状态下没有文件。
// 只有 SQLite 中的事务标识匹配旧值或新值时，才能决定恢复到哪个状态；
// 如果标识不匹配，保留日志原样。
type fileChange struct {
	ID       string
	Old, New string
}

type manifest struct {
	PreviousToken *string
	Token         string
	Files         []fileChange
}

func (tx *Session) Apply(changes []Change) error {
	if tx.err != nil {
		return tx.err
	}
	if len(changes) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(changes))
	for _, change := range changes {
		id := change.Entry.ID
		if !catalog.ValidID(id) || seen[id] {
			return errors.New("invalid or duplicate ID in change batch")
		}
		seen[id] = true
		if change.Delete {
			if change.Data != nil {
				return errors.New("delete change cannot contain config data")
			}
		} else {
			if err := change.Entry.Validate(); err != nil {
				return err
			}
			if change.Data != nil && (len(change.Data) > maxConfigBytes || Digest(change.Data) != change.Entry.Digest) {
				return errors.New("new config exceeds 16 MiB or has an invalid digest")
			}
		}
		if tx.db == nil && change.Data == nil {
			return errors.New("entry does not exist")
		}
	}
	if tx.db == nil {
		if err := tx.initialize(); err != nil {
			return err
		}
	}
	// 通常 With 已完成恢复。这里也处理同一会话中清理被中断后再次提交的情况。
	if _, err := tx.recover(""); err != nil {
		tx.err = err
		return err
	}
	sqlTx, err := tx.db.Begin()
	if err != nil {
		return err
	}
	defer sqlTx.Rollback()
	m, err := tx.stage(sqlTx, changes)
	if err != nil {
		// 暂存成功后才会写入正式配置，但同步失败时，清单可能已经发布。
		return tx.abort(sqlTx, err)
	}
	if len(m.Files) == 0 {
		return sqlTx.Commit()
	}
	return tx.commit(sqlTx, m)
}

func (tx *Session) stage(sqlTx *sql.Tx, changes []Change) (manifest, error) {
	var m manifest
	previous, err := databaseToken(sqlTx)
	if err != nil {
		return m, err
	}
	m.PreviousToken = &previous
	for _, change := range changes {
		e := change.Entry
		var previousDigest string
		err := sqlTx.QueryRow("SELECT digest FROM entries WHERE id = ?", e.ID).Scan(&previousDigest)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if change.Data == nil {
				return m, errors.New("entry does not exist")
			}
		case err != nil:
			return m, err
		case !catalog.ValidDigest(previousDigest):
			return m, errors.New("invalid existing entry digest")
		}
		if change.Data == nil && !change.Delete {
			if e.Digest != previousDigest {
				return m, errors.New("metadata-only change cannot alter config digest")
			}
		} else if err := tx.stageFile(&m, change, previousDigest); err != nil {
			return m, err
		}
		if err := writeEntry(sqlTx, change); err != nil {
			return m, err
		}
	}

	if len(m.Files) != 0 {
		raw, err := json.Marshal(m)
		if err != nil {
			return m, err
		}
		dir := tx.transactionPath()
		tmp := filepath.Join(dir, manifestName+".tmp")
		if err := createPrivateFile(tmp, raw); err != nil {
			return m, err
		}
		if err := os.Rename(tmp, filepath.Join(dir, manifestName)); err != nil {
			return m, err
		}
		if err := syncDir(dir); err != nil {
			return m, err
		}
	}
	return m, nil
}

func (tx *Session) stageFile(m *manifest, change Change, previousDigest string) error {
	dir := tx.transactionPath()
	if m.Token == "" {
		token, err := NewID()
		if err != nil {
			return err
		}
		if token == *m.PreviousToken {
			return errors.New("new library transaction token matches its predecessor")
		}
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		if err := syncDir(tx.store.Root); err != nil {
			return err
		}
		m.Token = token
	}

	file := fileChange{ID: change.Entry.ID, Old: previousDigest}
	path := tx.store.Path(file.ID)
	if previousDigest != "" {
		preimage, err := readConfig(path, previousDigest)
		if err != nil {
			return fmt.Errorf("cannot stage existing config: %w", err)
		}
		if err := createPrivateFile(filepath.Join(dir, file.ID+".old"), preimage); err != nil {
			return err
		}
	} else if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return errors.New("untracked config file already exists")
	}
	if !change.Delete {
		file.New = change.Entry.Digest
		if err := createPrivateFile(filepath.Join(dir, file.ID+".new"), change.Data); err != nil {
			return err
		}
	}
	m.Files = append(m.Files, file)
	return nil
}

func writeEntry(tx *sql.Tx, change Change) error {
	e := change.Entry
	if change.Delete {
		_, err := tx.Exec("DELETE FROM entries WHERE id = ?", e.ID)
		return err
	}
	tags := []byte("[]")
	if len(e.Tags) != 0 {
		// Entry.Validate 已校验每个字符串。
		var err error
		tags, err = json.Marshal(e.Tags)
		if err != nil {
			return err
		}
	}
	probeTime := ""
	if !e.Probe.Time.IsZero() {
		probeTime = e.Probe.Time.UTC().Format(probeTimeFormat)
	}
	_, err := tx.Exec(`INSERT INTO entries (`+entryColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET digest = excluded.digest, context = excluded.context,
		name = excluded.name, group_name = excluded.group_name, description = excluded.description, tags = excluded.tags,
		source_kind = excluded.source_kind, source_locator = excluded.source_locator, source_path = excluded.source_path,
		probe_time = excluded.probe_time, probe_status = excluded.probe_status, probe_version = excluded.probe_version`,
		e.ID, e.Digest, e.Context, e.Name, e.Group, e.Description, string(tags), e.Source.Kind, e.Source.Locator, e.Source.Path, probeTime, e.Probe.Status, e.Probe.Version)
	return err
}

func (tx *Session) commit(sqlTx *sql.Tx, m manifest) error {
	if _, err := sqlTx.Exec("UPDATE storage_state SET token = ? WHERE singleton = 1", m.Token); err != nil {
		return tx.abort(sqlTx, err)
	}
	if err := tx.install(m, true); err != nil {
		return tx.abort(sqlTx, err)
	}
	if err := sqlTx.Commit(); err != nil {
		if reopenErr := tx.reopenAfterCommit(); reopenErr != nil {
			tx.err = errors.Join(fmt.Errorf("library commit outcome could not be recovered: %w", err), reopenErr)
			return tx.err
		}
		committed, recoveryErr := tx.recover(m.Token)
		if recoveryErr != nil {
			tx.err = errors.Join(fmt.Errorf("library commit outcome could not be recovered: %w", err), recoveryErr)
			return tx.err
		}
		if !committed {
			return err
		}
		return nil
	}
	// 新配置和事务标识都已持久化。旧暂存文件清理失败，不应把已提交的操作报告为回滚。
	_ = tx.retire()
	return nil
}

func (tx *Session) reopenAfterCommit() error {
	closeErr := tx.db.Close()
	db, err := openDB(filepath.Join(tx.store.Root, dbName), "rw")
	tx.db = db
	if err != nil {
		return errors.Join(closeErr, err)
	}
	return errors.Join(closeErr, checkSchema(db))
}

func (tx *Session) abort(sqlTx *sql.Tx, cause error) error {
	if err := sqlTx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		tx.err = errors.Join(cause, err)
		return tx.err
	}
	_, err := tx.recover("")
	if err != nil {
		tx.err = err
	}
	return errors.Join(cause, err)
}

type rowQueryer interface {
	Query(string, ...any) (*sql.Rows, error)
}

func databaseToken(db rowQueryer) (string, error) {
	rows, err := db.Query("SELECT singleton, token FROM storage_state")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var singleton int
	var token string
	if !rows.Next() || rows.Scan(&singleton, &token) != nil || singleton != 1 || (token != "" && !catalog.ValidID(token)) || rows.Next() {
		return "", errors.New("invalid library transaction token")
	}
	return token, rows.Err()
}

func (tx *Session) transactionPath() string {
	return filepath.Join(tx.store.Root, transactionDir)
}

func (tx *Session) recover(commitToken string) (bool, error) {
	token, err := databaseToken(tx.db)
	if err != nil {
		return false, err
	}
	committed := commitToken != "" && token == commitToken
	if err := tx.clearRetired(); err != nil {
		return committed, err
	}
	dir := tx.transactionPath()
	if err := privateDir(dir); errors.Is(err, os.ErrNotExist) {
		return committed, nil
	} else if err != nil {
		return committed, err
	}
	m, err := readManifest(filepath.Join(dir, manifestName))
	if errors.Is(err, os.ErrNotExist) {
		// 清单发布前崩溃时，只会留下准备阶段的文件。
		return committed, tx.retire()
	}
	if err != nil {
		return committed, err
	}
	if token != m.Token && token != *m.PreviousToken {
		return committed, errors.New("library transaction does not match the database token")
	}
	if err := tx.install(m, token == m.Token); err != nil {
		return committed, err
	}
	// 移除清单前，先将已确认的 SQLite 结果持久化，即使 COMMIT 曾报告 I/O 错误。
	if err := syncPath(filepath.Join(tx.store.Root, dbName)); err != nil {
		return committed, err
	}
	if err := syncDir(tx.store.Root); err != nil {
		return committed, err
	}
	return committed, tx.retire()
}

func readManifest(path string) (manifest, error) {
	if err := privateFile(path); err != nil {
		return manifest{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return manifest{}, err
	}
	defer f.Close()
	var m manifest
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return manifest{}, errors.New("invalid library transaction manifest")
	}
	seen := make(map[string]bool, len(m.Files))
	if err := d.Decode(new(any)); err != io.EOF || !catalog.ValidID(m.Token) || len(m.Files) == 0 ||
		m.PreviousToken == nil || (*m.PreviousToken != "" && !catalog.ValidID(*m.PreviousToken)) || m.Token == *m.PreviousToken {
		return manifest{}, errors.New("invalid library transaction manifest")
	}
	for _, file := range m.Files {
		if !catalog.ValidID(file.ID) || seen[file.ID] || (file.Old == "" && file.New == "") ||
			(file.Old != "" && !catalog.ValidDigest(file.Old)) || (file.New != "" && !catalog.ValidDigest(file.New)) {
			return manifest{}, errors.New("invalid library transaction file")
		}
		seen[file.ID] = true
	}
	return m, nil
}

func (tx *Session) install(m manifest, forward bool) error {
	dir := tx.transactionPath()
	temp := filepath.Join(dir, "install")
	for _, file := range m.Files {
		dest := tx.store.Path(file.ID)
		var current string
		if data, err := readPrivateConfig(dest); err == nil {
			current = Digest(data)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if current != file.Old && current != file.New {
			return errors.New("managed config differs from both transaction states")
		}
		hash, suffix := file.Old, ".old"
		if forward {
			hash, suffix = file.New, ".new"
		}
		if current == hash {
			continue
		}
		if hash == "" {
			if err := os.Remove(dest); err != nil {
				return err
			}
			continue
		}
		src := filepath.Join(dir, file.ID+suffix)
		data, err := readConfig(src, hash)
		if err != nil {
			return fmt.Errorf("cannot install staged config: %w", err)
		}
		if err := removeFile(temp); err != nil {
			return err
		}
		if err := createPrivateFile(temp, data); err != nil {
			return err
		}
		if err := os.Rename(temp, dest); err != nil {
			return err
		}
	}
	if err := syncDir(filepath.Join(tx.store.Root, configDir)); err != nil {
		return err
	}
	return syncDir(dir)
}

func (tx *Session) retire() error {
	retired := filepath.Join(tx.store.Root, retiredDir)
	if err := os.Rename(tx.transactionPath(), retired); err != nil {
		return err
	}
	return tx.clearRetired()
}

func (tx *Session) clearRetired() error {
	retired := filepath.Join(tx.store.Root, retiredDir)
	if err := privateDir(retired); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	// 删除暂存文件前，先重命名并同步目录。这样即使递归清理时崩溃，也不会留下缺少数据的有效清单。
	if err := syncDir(tx.store.Root); err != nil {
		return err
	}
	if err := os.RemoveAll(retired); err != nil {
		return err
	}
	return syncDir(tx.store.Root)
}
