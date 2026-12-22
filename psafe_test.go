package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
)

// testdata/three.dat comes from gopwsafe's test databases.
func openThree(t *testing.T) *DB {
	t.Helper()
	db, err := openDB("testdata/three.dat", "three3#;")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestOpenWrongPassword(t *testing.T) {
	if _, err := openDB("testdata/three.dat", "nope"); err == nil || err.Error() != "wrong password" {
		t.Fatalf("got %v, want wrong password", err)
	}
}

func TestResolve(t *testing.T) {
	db := openThree(t)
	cases := map[string]string{
		"group1/three entry 1": "group1/three entry 1",  // exact path
		"GROUP2/THREE ENTRY 2": "group2/three entry 2",  // case-insensitive
		"three entry 3":        "group 3/three entry 3", // exact title
		"GROUP2":               "group2/three entry 2",  // one term
		"group 3":              "group 3/three entry 3", // terms
		"three1_user":          "group1/three entry 1",  // username
	}
	for q, want := range cases {
		e, err := db.Resolve(q)
		if err != nil {
			t.Errorf("%q: %v", q, err)
			continue
		}
		if e.Path() != want {
			t.Errorf("%q: got %s, want %s", q, e.Path(), want)
		}
	}
	var amb *ErrAmbiguous
	if _, err := db.Resolve("three"); !errors.As(err, &amb) || len(amb.Matches) != 3 {
		t.Errorf("three: got %v, want ambiguous with 3 matches", err)
	}
	// A scattered fuzzy match is not enough to name an entry.
	for _, q := range []string{"zzzz", "grp2"} {
		if _, err := db.Resolve(q); err == nil {
			t.Errorf("%s: expected no match", q)
		}
	}
}

func TestOpenRejectsBadHeader(t *testing.T) {
	dir := t.TempDir()
	junk := filepath.Join(dir, "junk.dat")
	if err := os.WriteFile(junk, []byte(strings.Repeat("x", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openDB(junk, "x"); err == nil || !strings.Contains(err.Error(), "not a Password Safe") {
		t.Errorf("junk file: got %v", err)
	}
	data, err := os.ReadFile("testdata/three.dat")
	if err != nil {
		t.Fatal(err)
	}
	copy(data[36:40], []byte{0xff, 0xff, 0xff, 0xff})
	slow := filepath.Join(dir, "slow.dat")
	if err := os.WriteFile(slow, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openDB(slow, "three3#;"); err == nil || !strings.Contains(err.Error(), "iterations") {
		t.Errorf("huge iteration count: got %v", err)
	}
}

func TestPrintable(t *testing.T) {
	if got := printable("a\x1b]52;c;eA==\x07b\tc\u009bd"); strings.ContainsAny(got, "\x1b\x07\t\u009b") {
		t.Errorf("control characters kept: %q", got)
	}
	if got := printable("Zürich › café"); got != "Zürich › café" {
		t.Errorf("text changed: %q", got)
	}
}

func TestWebURL(t *testing.T) {
	ok := map[string]string{
		"example.com/login":     "https://example.com/login",
		"http://example.com":    "http://example.com",
		" https://example.com ": "https://example.com",
	}
	for in, want := range ok {
		if got, err := webURL(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "file:///etc/passwd", "smb://host/share", "--help://x", "javascript://x/%0aalert(1)", "https://"} {
		if got, err := webURL(in); err == nil {
			t.Errorf("%q: accepted as %q", in, got)
		}
	}
}

func TestFilterNeverSearchesPasswords(t *testing.T) {
	db := openThree(t)
	if m := db.Filter("three1!@"); len(m) != 0 {
		t.Errorf("password text matched %d entries", len(m))
	}
}

func TestFieldsAndNotes(t *testing.T) {
	e, err := openThree(t).Resolve("group2/three entry 2")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"u", "user", "username"} {
		if v, _ := e.Field(f); v != "three2_user" {
			t.Errorf("%s: got %q", f, v)
		}
	}
	if n, _ := e.Field("notes"); strings.Contains(n, "\r") {
		t.Errorf("notes kept CR: %q", n)
	}
	if _, err := e.Field("bogus"); err == nil {
		t.Error("unknown field accepted")
	}
}

func TestGeneratePassword(t *testing.T) {
	for range 200 {
		pw, err := generatePassword(16, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(pw) != 16 {
			t.Fatalf("length %d", len(pw))
		}
		var lo, up, dg, sy bool
		for _, r := range pw {
			switch {
			case unicode.IsLower(r):
				lo = true
			case unicode.IsUpper(r):
				up = true
			case unicode.IsDigit(r):
				dg = true
			default:
				sy = true
			}
		}
		if !lo || !up || !dg || !sy {
			t.Fatalf("missing a character class: %s", pw)
		}
	}
	if _, err := generatePassword(3, true); err == nil {
		t.Error("expected error for length below class count")
	}
}

func TestParseFlagsAnywhere(t *testing.T) {
	o := &options{timeout: 30}
	rest, err := o.parse("get", []string{"github", "-f", "x.dat", "user", "-t", "5"})
	if err != nil {
		t.Fatal(err)
	}
	if o.file != "x.dat" || o.timeout != 5 || strings.Join(rest, ",") != "github,user" {
		t.Errorf("got file=%q timeout=%d rest=%v", o.file, o.timeout, rest)
	}
}

func TestCacheTimeout(t *testing.T) {
	t.Setenv("PSAFE_CACHE", "")
	cases := map[string]time.Duration{"": defaultCache, "5m": 5 * time.Minute, "off": 0, "0": 0, "1h": time.Hour}
	for in, want := range cases {
		got, err := cacheTimeout(in)
		if err != nil || got != want {
			t.Errorf("%q: got %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := cacheTimeout("soon"); err == nil {
		t.Error("expected an error for an invalid time")
	}
	t.Setenv("PSAFE_CACHE", "2m")
	if got, _ := cacheTimeout(""); got != 2*time.Minute {
		t.Errorf("PSAFE_CACHE: got %v", got)
	}
}
