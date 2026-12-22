package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tkuhlman/gopwsafe/pwsafe"
)

// copyThree copies testdata/three.dat to a temporary directory and opens
// it, with backups going to another temporary directory.
func copyThree(t *testing.T) *DB {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	data, err := os.ReadFile("testdata/three.dat")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "three.psafe3")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(path, "three3#;")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func byPath(t *testing.T, db *DB, path string) Entry {
	t.Helper()
	e, err := db.Resolve(path)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRoundTripIsLossless(t *testing.T) {
	db := copyThree(t)
	before := db.file.clone()
	data, err := db.file.clone().encode(db.password)
	if err != nil {
		t.Fatal(err)
	}
	back, err := decodeV3(data, db.password)
	if err != nil {
		t.Fatal(err)
	}
	if err := sameContent(before, back); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateKeepsOtherFields(t *testing.T) {
	db := copyThree(t)
	e := byPath(t, db, "group2/three entry 2")
	others := db.file.clone()
	c := changeOf(e.Rec)
	c.Notes = "new notes\nsecond line"
	if err := db.Update(e.ID, c); err != nil {
		t.Fatal(err)
	}

	// Reopen from disk with psafe's reader.
	re, err := openDB(db.Path, "three3#;")
	if err != nil {
		t.Fatal(err)
	}
	got := byPath(t, re, "group2/three entry 2")
	if got.Rec.Notes != "new notes\nsecond line" || got.Rec.Password != e.Rec.Password {
		t.Errorf("got notes %q password %q", got.Rec.Notes, got.Rec.Password)
	}
	// Every other record is byte-for-byte the same, and in the edited
	// record only the notes and modification time changed.
	for i, r := range others.records {
		nr := re.file.records[i]
		if hex.EncodeToString(r.get(fUUID)) != e.ID {
			if err := sameContent(&v3File{records: []fieldList{r}}, &v3File{records: []fieldList{nr}}); err != nil {
				t.Errorf("record %d changed: %v", i, err)
			}
			continue
		}
		for _, f := range r {
			if f.typ == fNotes || f.typ == fModTime {
				continue
			}
			if !bytes.Equal(nr.get(f.typ), f.data) {
				t.Errorf("field %#x changed", f.typ)
			}
		}
		if string(nr.get(fNotes)) != "new notes\r\nsecond line" {
			t.Errorf("notes stored as %q", nr.get(fNotes))
		}
	}

	// gopwsafe, an independent reader, opens the saved file too.
	v3, err := pwsafe.OpenPWSafeFile(db.Path, "three3#;")
	if err != nil {
		t.Fatalf("gopwsafe cannot open the saved file: %v", err)
	}
	if len(v3.Records) != 3 {
		t.Errorf("gopwsafe sees %d records", len(v3.Records))
	}

	// The previous file was backed up.
	baks, _ := filepath.Glob(filepath.Join(os.Getenv("XDG_STATE_HOME"), "psafe", "backups", "three.psafe3.*.bak"))
	if len(baks) != 1 {
		t.Errorf("got %d backups", len(baks))
	}
}

func TestAdd(t *testing.T) {
	db := copyThree(t)
	id, err := db.Add(Change{Group: "new.sub", Title: "added", Username: "me", Password: "s3cret", Notes: "a\nb"})
	if err != nil {
		t.Fatal(err)
	}
	re, err := openDB(db.Path, "three3#;")
	if err != nil {
		t.Fatal(err)
	}
	e := byPath(t, re, "new.sub/added")
	if e.ID != id || e.Rec.Password != "s3cret" || e.Rec.Notes != "a\nb" {
		t.Errorf("got %+v", e.Rec)
	}
	if len(re.Entries) != 4 {
		t.Errorf("%d entries", len(re.Entries))
	}
	// The same group, title and username cannot be added twice.
	if _, err := db.Add(Change{Group: "new.sub", Title: "added", Username: "me", Password: "x"}); err == nil {
		t.Error("duplicate entry accepted")
	}
	if _, err := db.Add(Change{Title: "no password"}); err == nil {
		t.Error("entry without a password accepted")
	}
}

func TestSaveRefusesWhenChangedOnDisk(t *testing.T) {
	db := copyThree(t)
	other, err := openDB(db.Path, "three3#;")
	if err != nil {
		t.Fatal(err)
	}
	e := byPath(t, db, "group1/three entry 1")
	c := changeOf(e.Rec)
	c.Password = "changed"
	if err := other.Update(e.ID, c); err != nil {
		t.Fatal(err)
	}
	c.Password = "changed again"
	if err := db.Update(e.ID, c); err != errChangedOnDisk {
		t.Errorf("got %v, want errChangedOnDisk", err)
	}
}

func TestSaveRespectsPasswordSafeLock(t *testing.T) {
	db := copyThree(t)
	host, _ := os.Hostname()
	e := byPath(t, db, "group1/three entry 1")
	c := changeOf(e.Rec)
	c.URL = "https://example.com"

	lock := lockPath(db.Path)
	// A running process (this one) holds the lock.
	mustWrite(t, lock, fmt.Appendf(nil, "me@%s:%d", host, os.Getpid()))
	if err := db.Update(e.ID, c); err == nil || !strings.Contains(err.Error(), "open in Password Safe") {
		t.Errorf("live lock: got %v", err)
	}
	// Another machine holds the lock.
	mustWrite(t, lock, []byte("me@elsewhere:1"))
	if err := db.Update(e.ID, c); err == nil {
		t.Error("lock from another machine ignored")
	}
	// A lock left by a process that is gone is replaced.
	mustWrite(t, lock, fmt.Appendf(nil, "me@%s:%d", host, 1<<22+12345))
	if err := db.Update(e.ID, c); err != nil {
		t.Errorf("stale lock: %v", err)
	}
	if _, err := os.Stat(lock); !os.IsNotExist(err) {
		t.Error("lock file left behind")
	}
}

func TestUnknownFieldsSurviveEdits(t *testing.T) {
	db := copyThree(t)
	// Give a record a field type psafe does not know, such as a TOTP
	// setting, and save it through the encoder.
	db.file.records[0] = append(db.file.records[0], field{0x21, []byte{0x01}})
	data, err := db.file.encode(db.password)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, db.Path, data)
	db, err = openDB(db.Path, "three3#;")
	if err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(db.file.records[0].get(fUUID))
	var e Entry
	for _, x := range db.Entries {
		if x.ID == id {
			e = x
		}
	}
	c := changeOf(e.Rec)
	c.Username = "renamed"
	if err := db.Update(id, c); err != nil {
		t.Fatal(err)
	}
	re, _ := openDB(db.Path, "three3#;")
	if got := re.file.records[0].get(0x21); !bytes.Equal(got, []byte{0x01}) {
		t.Errorf("unknown field lost: %v", got)
	}
}

func TestPasswordHistory(t *testing.T) {
	old := timeField(time.Unix(0x5f000000, 0))
	h, ok := addHistory([]byte("10200"), "first", old, nil)
	if !ok || string(h) != "102015f0000000005first" {
		t.Fatalf("got %q %v", h, ok)
	}
	h, _ = addHistory(h, "second", old, nil)
	h, _ = addHistory(h, "third", old, nil)
	// The list keeps the newest two.
	if string(h) != "102025f0000000006second5f0000000005third" {
		t.Errorf("got %q", h)
	}
	if _, ok := addHistory([]byte("00300"), "x", old, nil); ok {
		t.Error("history added while switched off")
	}
}

func TestAliasShowsBasePassword(t *testing.T) {
	db := copyThree(t)
	base := byPath(t, db, "group1/three entry 1")
	db.file.records[1] = db.file.records[1].set(fPassword, []byte("[["+base.ID+"]]"))
	es := entriesFrom(db.file)
	for _, e := range es {
		if e.ID == hex.EncodeToString(db.file.records[1].get(fUUID)) {
			if !e.Rec.Alias || e.Rec.Password != base.Rec.Password {
				t.Errorf("alias: %+v", e.Rec)
			}
			c := changeOf(e.Rec)
			c.Notes = "x"
			if err := db.Update(e.ID, c); err == nil {
				t.Error("alias edit accepted")
			}
		}
	}
}

func TestDiskSumTracksSaves(t *testing.T) {
	db := copyThree(t)
	e := byPath(t, db, "group1/three entry 1")
	for i := range 3 {
		c := changeOf(e.Rec)
		c.Notes = fmt.Sprint("edit ", i)
		if err := db.Update(e.ID, c); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	data, _ := os.ReadFile(db.Path)
	if sha256.Sum256(data) != db.diskSum {
		t.Error("disk sum out of date")
	}
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
