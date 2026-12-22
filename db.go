package main

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/sahilm/fuzzy"
	"github.com/tkuhlman/gopwsafe/pwsafe"
	"golang.org/x/term"
)

// Entry is one record of the database, with the fields psafe shows.
type Entry struct {
	ID  string
	Rec pwsafe.Record
}

// Path names an entry as Group/Title, the form the CLI accepts and prints.
func (e Entry) Path() string {
	if e.Rec.Group == "" {
		return e.Rec.Title
	}
	return e.Rec.Group + "/" + e.Rec.Title
}

// haystack is the text searched for an entry. Passwords and notes are
// never searched.
func (e Entry) haystack() string {
	return strings.Join([]string{e.Path(), e.Rec.Username, e.Rec.URL, e.Rec.Email}, " ")
}

// fields lists the fields an entry can return, in display order.
var fields = []string{"password", "username", "url", "email", "notes", "title", "group", "autotype", "runcommand"}

var fieldAliases = map[string]string{
	"pass": "password", "pw": "password", "p": "password",
	"user": "username", "login": "username", "u": "username",
	"link": "url", "l": "url",
	"mail": "email", "e": "email",
	"note": "notes", "n": "notes",
}

// canonicalField returns the full name of a field or alias.
func canonicalField(name string) string {
	name = strings.ToLower(name)
	if a, ok := fieldAliases[name]; ok {
		return a
	}
	return name
}

// isField reports whether name is a field name or alias.
func isField(name string) bool {
	_, err := Entry{}.Field(name)
	return err == nil
}

// Field returns the named field of an entry.
func (e Entry) Field(name string) (string, error) {
	name = strings.ToLower(name)
	if a, ok := fieldAliases[name]; ok {
		name = a
	}
	r := e.Rec
	switch name {
	case "password":
		return r.Password, nil
	case "username":
		return r.Username, nil
	case "url":
		return r.URL, nil
	case "email":
		return r.Email, nil
	case "notes":
		return r.Notes, nil
	case "title":
		return r.Title, nil
	case "group":
		return r.Group, nil
	case "autotype":
		return r.Autotype, nil
	case "runcommand":
		return r.RunCommand, nil
	}
	return "", fmt.Errorf("unknown field %q (fields: %s)", name, strings.Join(fields, ", "))
}

// DB holds the decrypted entries, sorted by path.
type DB struct {
	Path    string
	Entries []Entry
	// CacheFor is how long the cached master password lives after each
	// use, or 0 when it is not cached.
	CacheFor time.Duration
}

// defaultDBPath finds the database to open: the -f flag, then $PSAFE_DB,
// then the file Password Safe last opened.
func defaultDBPath() (string, error) {
	if p := os.Getenv("PSAFE_DB"); p != "" {
		return p, nil
	}
	if p := pwsafeCurrentFile(); p != "" {
		return p, nil
	}
	return "", errors.New("no database given: use -f <file> or set PSAFE_DB")
}

// pwsafeCurrentFile reads the database path Password Safe last used from
// its config file, so psafe opens the same file with no setup.
func pwsafeCurrentFile() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	for _, p := range []string{
		filepath.Join(cfgDir, "pwsafe", "pwsafe.cfg"),
		filepath.Join(os.Getenv("HOME"), ".pwsafe", "pwsafe.cfg"),
	} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		dec := xml.NewDecoder(f)
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok && strings.EqualFold(se.Name.Local, "currentfile") {
				var v string
				if dec.DecodeElement(&v, &se) == nil && strings.TrimSpace(v) != "" {
					f.Close()
					return strings.TrimSpace(v)
				}
			}
		}
		f.Close()
	}
	return ""
}

// readPassword gets the master password: from stdin with --password-stdin,
// from the command in $PSAFE_PASSWORD_CMD, or by prompting on the terminal.
func readPassword(path string, fromStdin bool) (string, error) {
	if fromStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	if cmdline := os.Getenv("PSAFE_PASSWORD_CMD"); cmdline != "" {
		out, err := exec.Command("sh", "-c", cmdline).Output()
		if err != nil {
			return "", fmt.Errorf("PSAFE_PASSWORD_CMD failed: %w", err)
		}
		return strings.TrimRight(string(out), "\r\n"), nil
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("no terminal for the password prompt: use --password-stdin or PSAFE_PASSWORD_CMD")
	}
	defer tty.Close()
	fmt.Fprintf(tty, "Password for %s: ", filepath.Base(path))
	pw, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(tty)
	if err != nil {
		return "", err
	}
	return string(pw), nil
}

// maxIterations bounds the key-stretching count read from the file.
// Password Safe writes a few thousand to a few million; a far larger value
// would keep psafe computing for hours before it could check the password.
const maxIterations = 50_000_000

// checkHeader reads the unencrypted start of the file (tag, salt and
// iteration count) and rejects files psafe should not try to open.
func checkHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var hdr [40]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil || string(hdr[:4]) != "PWS3" {
		return fmt.Errorf("%s is not a Password Safe v3 database", path)
	}
	if iter := binary.LittleEndian.Uint32(hdr[36:]); iter > maxIterations {
		return fmt.Errorf("%s asks for %d key-stretching iterations; psafe accepts up to %d", path, iter, maxIterations)
	}
	return nil
}

// printable makes a database field safe to print: control characters,
// which include terminal escape sequences, are replaced. Tabs become
// spaces.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return unicode.ReplacementChar
		}
		return r
	}, s)
}

// openDB decrypts the database at path.
func openDB(path, password string) (*DB, error) {
	if err := checkHeader(path); err != nil {
		return nil, err
	}
	v3, err := pwsafe.OpenPWSafeFile(path, password)
	if err != nil {
		if strings.Contains(err.Error(), "invalid password") {
			return nil, errors.New("wrong password")
		}
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	db := &DB{Path: path}
	for id, rec := range v3.Records {
		// Password Safe stores notes with Windows line endings.
		rec.Notes = strings.ReplaceAll(rec.Notes, "\r\n", "\n")
		db.Entries = append(db.Entries, Entry{ID: hex.EncodeToString(id[:]), Rec: rec})
	}
	sort.Slice(db.Entries, func(i, j int) bool {
		return strings.ToLower(db.Entries[i].Path()) < strings.ToLower(db.Entries[j].Path())
	})
	return db, nil
}

// Filter returns the entries matching every whitespace-separated term of
// query, best matches first. Each term is matched fuzzily against the path,
// username, URL and email. An empty query returns every entry.
func (db *DB) Filter(query string) []Entry {
	return filterEntries(db.Entries, query, false)
}

// ownHaystack is an entry's text without its group.
func (e Entry) ownHaystack() string {
	return strings.Join([]string{e.Rec.Title, e.Rec.Username, e.Rec.URL, e.Rec.Email}, " ")
}

// filterEntries matches entries as Filter does. With own set, an entry must
// also match at least one term in its own fields, not only in its group
// name, so a search for a group name finds the group rather than every
// entry inside it.
func filterEntries(entries []Entry, query string, own bool) []Entry {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return entries
	}
	hay := make([]string, len(entries))
	for i, e := range entries {
		hay[i] = e.haystack()
	}
	var out []Entry
	for _, r := range rank(hay, terms) {
		e := entries[r.index]
		if own && !matchesAny(e.ownHaystack(), terms) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func matchesAny(s string, terms []string) bool {
	for _, t := range terms {
		if len(fuzzy.Find(t, []string{s})) > 0 {
			return true
		}
	}
	return false
}

type ranked struct{ index, score int }

// rank returns the indexes of hay matching every term, best first. Each
// term is matched fuzzily; a plain substring match scores higher than a
// scattered one.
func rank(hay []string, terms []string) []ranked {
	score := make(map[int]int)
	for n, t := range terms {
		seen := make(map[int]bool)
		for _, m := range fuzzy.Find(t, hay) {
			if n == 0 || hasKey(score, m.Index) {
				score[m.Index] += m.Score
				if strings.Contains(strings.ToLower(hay[m.Index]), strings.ToLower(t)) {
					score[m.Index] += 100
				}
				seen[m.Index] = true
			}
		}
		for i := range score {
			if !seen[i] {
				delete(score, i)
			}
		}
	}
	out := make([]ranked, 0, len(score))
	for i, sc := range score {
		out = append(out, ranked{i, sc})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].score != out[b].score {
			return out[a].score > out[b].score
		}
		return out[a].index < out[b].index
	})
	return out
}

func hasKey(m map[int]int, k int) bool { _, ok := m[k]; return ok }

// ErrAmbiguous reports a query that matches more than one entry.
type ErrAmbiguous struct {
	Query   string
	Matches []Entry
}

func (e *ErrAmbiguous) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q matches %d entries; be more specific:", e.Query, len(e.Matches))
	for i, m := range e.Matches {
		if i == 10 {
			fmt.Fprintf(&b, "\n  ... and %d more", len(e.Matches)-10)
			break
		}
		fmt.Fprintf(&b, "\n  %s", printable(m.Path()))
	}
	return b.String()
}

// Resolve finds the single entry a query names: an exact Group/Title path,
// then an exact title, then the only entry that contains every search term.
// Terms must appear as written (in any letter case): a scattered fuzzy
// match is fine in the picker, where the result is on screen, but here it
// could hand a script the secret of an unrelated entry.
func (db *DB) Resolve(query string) (Entry, error) {
	q := strings.TrimSpace(query)
	for _, e := range db.Entries {
		if strings.EqualFold(e.Path(), q) {
			return e, nil
		}
	}
	var byTitle []Entry
	for _, e := range db.Entries {
		if strings.EqualFold(e.Rec.Title, q) {
			byTitle = append(byTitle, e)
		}
	}
	if len(byTitle) == 1 {
		return byTitle[0], nil
	}
	if len(byTitle) > 1 {
		return Entry{}, &ErrAmbiguous{Query: query, Matches: byTitle}
	}
	var m []Entry
	for _, e := range db.Filter(q) {
		hay, all := strings.ToLower(e.haystack()), true
		for _, t := range strings.Fields(strings.ToLower(q)) {
			all = all && strings.Contains(hay, t)
		}
		if all {
			m = append(m, e)
		}
	}
	switch len(m) {
	case 0:
		return Entry{}, fmt.Errorf("no entry matches %q", query)
	case 1:
		return m[0], nil
	}
	return Entry{}, &ErrAmbiguous{Query: query, Matches: m}
}
