package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/tkuhlman/gopwsafe/pwsafe"
)

func TestSplitGroup(t *testing.T) {
	got := strings.Join(splitGroup(`Work.Web\.sites.Email`), "|")
	if got != "Work|Web.sites|Email" {
		t.Errorf("got %q", got)
	}
	if splitGroup("") != nil {
		t.Error("empty group should have no parts")
	}
}

// nestedDB writes a small database with nested groups and opens it.
func nestedDB(t *testing.T) *DB {
	t.Helper()
	v3 := pwsafe.NewV3("nested", "pw")
	for _, r := range []pwsafe.Record{
		{Group: "Work.Email", Title: "gmail", Username: "me", Password: "x"},
		{Group: "Work.Email", Title: "fastmail", Password: "x"},
		{Group: "Work", Title: "github", Password: "x"},
		{Group: "Home", Title: "bank", Password: "x"},
		{Title: "loose", Password: "x"},
	} {
		v3.SetRecord(r)
	}
	path := filepath.Join(t.TempDir(), "nested.psafe3")
	if err := pwsafe.WritePWSafeFile(v3, path); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(path, "pw")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func render(rows []row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(strings.Repeat("  ", r.depth))
		if r.isGroup() {
			b.WriteString("[" + r.group.name + "]")
		} else {
			b.WriteString(r.entry.Rec.Title)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func TestTree(t *testing.T) {
	db := nestedDB(t)
	tree := buildTree(db.Entries)
	if tree.count != 5 || tree.children["Work"].count != 3 {
		t.Errorf("counts: root %d, Work %d", tree.count, tree.children["Work"].count)
	}
	all := render(flatten(tree, 0, func(*treeNode) bool { return true }, nil))
	want := "[Home]\n  bank\n[Work]\n  [Email]\n    fastmail\n    gmail\n  github\nloose\n"
	if all != want {
		t.Errorf("open tree:\n%s\nwant:\n%s", all, want)
	}
	closed := render(flatten(tree, 0, func(*treeNode) bool { return false }, nil))
	if closed != "[Home]\n[Work]\nloose\n" {
		t.Errorf("closed tree:\n%s", closed)
	}
	// A search keeps only the matches and the groups above them.
	got := render(flatten(buildTree(db.Filter("gmail")), 0, func(*treeNode) bool { return true }, nil))
	if got != "[Work]\n  [Email]\n    gmail\n" {
		t.Errorf("search tree:\n%s", got)
	}
}

func TestMatchGroups(t *testing.T) {
	db := nestedDB(t)
	cases := map[string]string{
		"work":       "Work",
		"email":      "Work\x00Email",
		"work email": "Work\x00Email",
		"bank":       "",
	}
	for q, want := range cases {
		got := strings.Join(matchGroups(db.Entries, q), ",")
		if got != want {
			t.Errorf("%q: got %q, want %q", q, got, want)
		}
	}
}

func TestFilterOwn(t *testing.T) {
	db := nestedDB(t)
	// "work" names a group, so no entry matches it by itself.
	if got := filterEntries(db.Entries, "work", true); len(got) != 0 {
		t.Errorf("work: got %d entries", len(got))
	}
	got := filterEntries(db.Entries, "work git", true)
	if len(got) != 1 || got[0].Rec.Title != "github" {
		t.Errorf("work git: got %v", got)
	}
}
