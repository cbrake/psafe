package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Record is the part of a database record psafe shows and edits.
type Record struct {
	UUID       [16]byte
	Group      string
	Title      string
	Username   string
	Password   string
	Notes      string
	URL        string
	Email      string
	Autotype   string
	RunCommand string
	ModTime    time.Time
	Protected  bool
	// Alias is set for an entry whose password is another entry's
	// password; Shortcut for an entry that is entirely another entry.
	Alias, Shortcut bool
}

var (
	aliasRe    = regexp.MustCompile(`^\[\[([0-9a-fA-F]{32})\]\]$`)
	shortcutRe = regexp.MustCompile(`^\[~([0-9a-fA-F]{32})~\]$`)
)

func recordFrom(fs fieldList) Record {
	var r Record
	copy(r.UUID[:], fs.get(fUUID))
	s := func(t byte) string { return string(fs.get(t)) }
	r.Group, r.Title, r.Username, r.Password = s(fGroup), s(fTitle), s(fUsername), s(fPassword)
	// Password Safe stores notes with Windows line endings.
	r.Notes = strings.ReplaceAll(s(fNotes), "\r\n", "\n")
	r.URL, r.Email, r.Autotype, r.RunCommand = s(fURL), s(fEmail), s(fAutotype), s(fRunCommand)
	r.ModTime = fieldTime(fs.get(fModTime))
	if p := fs.get(fProtected); len(p) > 0 && p[0] != 0 {
		r.Protected = true
	}
	return r
}

// entriesFrom builds the entries of a file, sorted by path. Aliases take
// their base entry's password and shortcuts all of their base's fields, as
// Password Safe shows them.
func entriesFrom(f *v3File) []Entry {
	byID := map[string]Record{}
	recs := make([]Record, len(f.records))
	for i, fs := range f.records {
		recs[i] = recordFrom(fs)
		byID[hex.EncodeToString(recs[i].UUID[:])] = recs[i]
	}
	out := make([]Entry, 0, len(recs))
	for _, r := range recs {
		if m := aliasRe.FindStringSubmatch(r.Password); m != nil {
			if base, ok := byID[strings.ToLower(m[1])]; ok {
				r.Password, r.Alias = base.Password, true
			}
		} else if m := shortcutRe.FindStringSubmatch(r.Password); m != nil {
			if base, ok := byID[strings.ToLower(m[1])]; ok {
				g, t, id := r.Group, r.Title, r.UUID
				r = base
				r.Group, r.Title, r.UUID, r.Shortcut = g, t, id, true
			}
		}
		out = append(out, Entry{ID: hex.EncodeToString(r.UUID[:]), Rec: r})
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Path()) < strings.ToLower(out[j].Path())
	})
	return out
}

// Change holds the fields psafe edits. Saving it replaces those fields of
// an entry; every other field is kept as it is.
type Change struct {
	Group, Title, Username, Password, URL, Email, Notes string
}

func changeOf(r Record) Change {
	return Change{r.Group, r.Title, r.Username, r.Password, r.URL, r.Email, r.Notes}
}

func (c Change) validate() error {
	switch {
	case strings.TrimSpace(c.Title) == "":
		return errors.New("an entry needs a title")
	case c.Password == "":
		return errors.New("an entry needs a password")
	}
	for _, s := range []string{c.Group, c.Title, c.Username, c.Password, c.URL, c.Email, c.Notes} {
		if !utf8.ValidString(s) {
			return errors.New("text is not valid UTF-8")
		}
	}
	return nil
}

// notesField stores notes with Windows line endings, as Password Safe does.
func notesField(s string) []byte {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return []byte(strings.ReplaceAll(s, "\n", "\r\n"))
}

// apply writes a change into a record's fields at time now.
func apply(fs fieldList, c Change, now time.Time) fieldList {
	old := recordFrom(fs)
	changed := false
	set := func(t byte, v []byte, was string) {
		if string(v) != was && !(t == fNotes && strings.ReplaceAll(string(v), "\r\n", "\n") == was) {
			fs = fs.set(t, v)
			changed = true
		}
	}
	set(fGroup, []byte(c.Group), old.Group)
	set(fTitle, []byte(c.Title), old.Title)
	set(fUsername, []byte(c.Username), old.Username)
	set(fURL, []byte(c.URL), old.URL)
	set(fEmail, []byte(c.Email), old.Email)
	set(fNotes, notesField(c.Notes), old.Notes)
	if c.Password != old.Password {
		if h, ok := addHistory(fs.get(fPasswordHistory), old.Password, fs.get(fPasswordModTime), fs.get(fCreateTime)); ok {
			fs = fs.set(fPasswordHistory, h)
		}
		fs = fs.set(fPassword, []byte(c.Password))
		fs = fs.set(fPasswordModTime, timeField(now))
		changed = true
	}
	if changed {
		fs = fs.set(fModTime, timeField(now))
	}
	return fs
}

// newRecord creates the fields of a new entry.
func newRecord(c Change, now time.Time) (fieldList, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	id[6] = id[6]&0x0f | 0x40 // RFC 4122 version 4
	id[8] = id[8]&0x3f | 0x80
	fs := fieldList{{fUUID, id[:]}}
	fs = fs.set(fGroup, []byte(c.Group))
	fs = fs.set(fTitle, []byte(c.Title))
	fs = fs.set(fUsername, []byte(c.Username))
	fs = fs.set(fNotes, notesField(c.Notes))
	fs = fs.set(fPassword, []byte(c.Password))
	fs = fs.set(fCreateTime, timeField(now))
	fs = fs.set(fPasswordModTime, timeField(now))
	fs = fs.set(fModTime, timeField(now))
	fs = fs.set(fURL, []byte(c.URL))
	fs = fs.set(fEmail, []byte(c.Email))
	return fs, nil
}

// addHistory adds the old password to an entry's password history when
// the entry keeps one ("1mmnn..." in formatV3.txt note [12]): the oldest
// entries go once the list is full. It returns false, leaving the history
// as it is, when the entry keeps no history or the field cannot be read.
func addHistory(h []byte, oldPassword string, pwModTime, createTime []byte) ([]byte, bool) {
	s := string(h)
	if len(s) < 5 || s[0] != '1' {
		return nil, false
	}
	var maxN, n int
	if _, err := fmt.Sscanf(s[1:5], "%02x%02x", &maxN, &n); err != nil || maxN == 0 {
		return nil, false
	}
	// Split the existing list into its items.
	type item struct {
		t  string
		pw string
	}
	var items []item
	rest := s[5:]
	for i := 0; i < n; i++ {
		if len(rest) < 12 {
			return nil, false
		}
		var l int
		if _, err := fmt.Sscanf(rest[8:12], "%04x", &l); err != nil {
			return nil, false
		}
		r := []rune(rest[12:])
		if l > len(r) {
			return nil, false
		}
		items = append(items, item{rest[:8], string(r[:l])})
		rest = string(r[l:])
	}
	if rest != "" {
		return nil, false
	}
	// The old password was set when the password last changed, or when
	// the entry was created.
	set := fieldTime(pwModTime)
	if set.IsZero() {
		set = fieldTime(createTime)
	}
	items = append(items, item{fmt.Sprintf("%08x", uint32(set.Unix())), oldPassword})
	if len(items) > maxN {
		items = items[len(items)-maxN:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "1%02x%02x", maxN, len(items))
	for _, it := range items {
		fmt.Fprintf(&b, "%s%04x%s", it.t, utf8.RuneCountInString(it.pw), it.pw)
	}
	return []byte(b.String()), true
}
