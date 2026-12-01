package library

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	transactionDir = ".transaction"
	retiredDir     = ".transaction-retired"
	manifestName   = "manifest.json"
)

// Old and New authenticate the immutable staged files; an empty digest means
// the corresponding entry has no file. Only the old or new SQLite token may
// select the end state; an unrelated token leaves the journal intact.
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
		if !validHex(id, 32) || seen[id] {
			return errors.New("invalid or duplicate ID in change batch")
		}
		seen[id] = true
		if change.Delete {
			if change.Data != nil {
				return errors.New("delete change cannot contain config data")
			}
		} else {
			if err := validateEntry(change.Entry); err != nil {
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
	// Normally With has already recovered. This also handles a caller
	// applying again in the same session after an interrupted cleanup.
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
		// No config is installed until stage returns successfully, but a
		// manifest may already be published when a sync fails.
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
		case !validHex(previousDigest, 64):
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
		// validateEntry has already checked every string.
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
	// The new configs and token are durable. Failing to discard the old
	// stages cannot turn a committed operation into a reported rollback.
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
	if !rows.Next() || rows.Scan(&singleton, &token) != nil || singleton != 1 || (token != "" && !validHex(token, 32)) || rows.Next() {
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
		// A crash before manifest publication leaves only preparation files.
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
	// Also make the observed SQLite outcome durable before retiring the
	// manifest, including when COMMIT itself reported an I/O error.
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
	if err := d.Decode(new(any)); err != io.EOF || !validHex(m.Token, 32) || len(m.Files) == 0 ||
		m.PreviousToken == nil || (*m.PreviousToken != "" && !validHex(*m.PreviousToken, 32)) || m.Token == *m.PreviousToken {
		return manifest{}, errors.New("invalid library transaction manifest")
	}
	for _, file := range m.Files {
		if !validHex(file.ID, 32) || seen[file.ID] || (file.Old == "" && file.New == "") ||
			(file.Old != "" && !validHex(file.Old, 64)) || (file.New != "" && !validHex(file.New, 64)) {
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
	// Retire by durable rename before removing any staged files. A crash
	// during recursive cleanup must not leave a manifest without its data.
	if err := syncDir(tx.store.Root); err != nil {
		return err
	}
	if err := os.RemoveAll(retired); err != nil {
		return err
	}
	return syncDir(tx.store.Root)
}
