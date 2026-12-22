package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// keepBackups is how many backups psafe keeps for each database.
const keepBackups = 20

var errChangedOnDisk = errors.New("the database changed on disk since psafe opened it; quit and open it again to edit")

// Update saves a change to the entry with the given ID.
func (db *DB) Update(id string, c Change) error {
	if err := c.validate(); err != nil {
		return err
	}
	f := db.file.clone()
	i := db.recordIndex(f, id)
	if i < 0 {
		return errors.New("entry not found")
	}
	r := recordFrom(f.records[i])
	switch {
	case r.Protected:
		return errors.New("this entry is protected in Password Safe; unprotect it there to edit it")
	case aliasRe.MatchString(r.Password) || shortcutRe.MatchString(r.Password):
		return errors.New("this entry is an alias or shortcut; edit it in Password Safe")
	}
	if c.Group != r.Group || c.Title != r.Title || c.Username != r.Username {
		if err := db.checkUnique(f, c, id); err != nil {
			return err
		}
	}
	f.records[i] = apply(f.records[i], c, time.Now())
	return db.save(f)
}

// Add saves a new entry and returns its ID.
func (db *DB) Add(c Change) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	f := db.file.clone()
	if err := db.checkUnique(f, c, ""); err != nil {
		return "", err
	}
	rec, err := newRecord(c, time.Now())
	if err != nil {
		return "", err
	}
	f.records = append(f.records, rec)
	if err := db.save(f); err != nil {
		return "", err
	}
	return hex.EncodeToString(rec.get(fUUID)), nil
}

func (db *DB) recordIndex(f *v3File, id string) int {
	for i, r := range f.records {
		if hex.EncodeToString(r.get(fUUID)) == id {
			return i
		}
	}
	return -1
}

// checkUnique enforces Password Safe's rule that no two entries share the
// same group, title and username.
func (db *DB) checkUnique(f *v3File, c Change, id string) error {
	for _, fs := range f.records {
		r := recordFrom(fs)
		if hex.EncodeToString(r.UUID[:]) == id {
			continue
		}
		if r.Group == c.Group && r.Title == c.Title && r.Username == c.Username {
			return fmt.Errorf("another entry already has this group, title and username")
		}
	}
	return nil
}

// save writes f to the database file safely:
//
//   - it refuses when Password Safe has the database open (its lock
//     file), or when the file changed since psafe read it;
//   - it takes Password Safe's lock while writing;
//   - it decrypts what it is about to write and checks it holds exactly
//     the intended content;
//   - it backs up the current file, then writes a temporary file next to
//     it and renames it into place, so the database is never half written.
func (db *DB) save(f *v3File) error {
	unlock, err := lockDB(db.Path)
	if err != nil {
		return err
	}
	defer unlock()

	cur, err := os.ReadFile(db.Path)
	if err != nil {
		return err
	}
	if sha256.Sum256(cur) != db.diskSum {
		return errChangedOnDisk
	}

	now := time.Now()
	f.header = f.header.set(hdrLastSave, timeField(now))
	f.header = f.header.set(hdrLastSaveWhat, []byte("psafe "+version))
	if u, err := user.Current(); err == nil {
		f.header = f.header.set(hdrLastSaveUser, []byte(u.Username))
	}
	if h, err := os.Hostname(); err == nil {
		f.header = f.header.set(hdrLastSaveHost, []byte(h))
	}

	data, err := f.encode(db.password)
	if err != nil {
		return err
	}
	check := &v3File{stretched: f.stretched}
	if err := check.decryptBody(data); err != nil {
		return fmt.Errorf("not saved: the new file failed its check: %w", err)
	}
	if err := sameContent(f, check); err != nil {
		return fmt.Errorf("not saved: the new file failed its check: %w", err)
	}

	if err := backup(db.Path, cur, now); err != nil {
		return fmt.Errorf("not saved: backup failed: %w", err)
	}
	if err := writeAtomic(db.Path, data); err != nil {
		return fmt.Errorf("not saved: %w", err)
	}
	db.file = f
	db.diskSum = sha256.Sum256(data)
	db.Entries = entriesFrom(f)
	return nil
}

// lockPath is Password Safe's lock file for a database: the file name
// with its extension replaced by .plk (src/os/unix/file.cpp).
func lockPath(path string) string {
	if strings.HasSuffix(path, ".cfg") {
		return path + ".plk"
	}
	if i := strings.LastIndex(path, "."); i >= 0 {
		return path[:i] + ".plk"
	}
	return path + ".plk"
}

// lockDB takes Password Safe's lock on a database. A lock left by a
// process that is no longer running on this machine is replaced.
func lockDB(path string) (func(), error) {
	lp := lockPath(path)
	host, _ := os.Hostname()
	name := "unknown"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	for range 2 {
		fh, err := os.OpenFile(lp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(fh, "%s@%s:%d", name, host, os.Getpid())
			fh.Close()
			return func() { os.Remove(lp) }, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf("cannot lock the database: %w", err)
		}
		b, _ := os.ReadFile(lp)
		locker := strings.TrimSpace(string(b))
		if !staleLock(locker, host) {
			return nil, fmt.Errorf("the database is open in Password Safe (%s); close it there first", locker)
		}
		os.Remove(lp)
	}
	return nil, errors.New("cannot lock the database")
}

// staleLock reports whether a lock ("user@host:pid") was left by a process
// on this machine that is no longer running.
func staleLock(locker, host string) bool {
	at, colon := strings.Index(locker, "@"), strings.LastIndex(locker, ":")
	if at < 0 || colon < at || locker[at+1:colon] != host {
		return false
	}
	pid, err := strconv.Atoi(locker[colon+1:])
	if err != nil || pid <= 0 {
		return false
	}
	err = syscall.Kill(pid, 0)
	return errors.Is(err, syscall.ESRCH)
}

// backup copies the current database into ~/.local/state/psafe/backups
// and keeps the newest keepBackups copies of it. Backups are encrypted with
// the same master password as the database.
func backup(path string, data []byte, now time.Time) error {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), ".local", "state")
	}
	dir = filepath.Join(dir, "psafe", "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	base := filepath.Base(path)
	name := filepath.Join(dir, base+"."+now.Format("20060102-150405")+".bak")
	if err := writeAtomic(name, data); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, base+".*.bak"))
	sort.Strings(old)
	for len(old) > keepBackups {
		os.Remove(old[0])
		old = old[1:]
	}
	return nil
}

// writeAtomic writes data to a temporary file next to path, flushes it to
// disk, and renames it over path, keeping path's permissions.
func writeAtomic(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".psafe-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Read it back before replacing the database.
	back, err := os.ReadFile(tmp.Name())
	if err != nil || !bytes.Equal(back, data) {
		return errors.New("the written file does not read back correctly")
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}
