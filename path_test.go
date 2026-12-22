package main

import (
	"strings"
	"testing"
)

func TestParseSearch(t *testing.T) {
	cases := []struct {
		in      string
		ok, abs bool
		parts   string
		term    string
	}{
		{"gmail", false, false, "", "gmail"},
		{"work/em/gm", true, false, "work|em", "gm"},
		{"work/", true, false, "work", ""},
		{"/home/bank", true, true, "home", "bank"},
		{"/", true, true, "", ""},
		{`https:\/\/x`, false, false, "", "https://x"},
	}
	for _, c := range cases {
		p, ok := parseSearch(c.in)
		if ok != c.ok || p.absolute != c.abs || strings.Join(p.parts, "|") != c.parts || p.term != c.term {
			t.Errorf("%q: got ok=%v %+v", c.in, ok, p)
		}
	}
}

func TestResolvePath(t *testing.T) {
	db := nestedDB(t)
	cases := map[string]string{
		"work":       "Work",
		"WO|em":      "Work\x00Email",
		"w|e":        "Work\x00Email", // prefix at each level
		"wrk":        "Work",          // fuzzy fallback
		"home|email": "",              // no Email in Home
	}
	for in, want := range cases {
		keys, _ := resolvePath(db.Entries, "", strings.Split(in, "|"))
		if got := strings.Join(keys, ","); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	// Relative to a pinned group.
	keys, _ := resolvePath(inGroup(db.Entries, "Work"), "Work", []string{"em"})
	if strings.Join(keys, ",") != "Work\x00Email" {
		t.Errorf("relative: got %q", keys)
	}
	if _, failed := resolvePath(db.Entries, "", []string{"zzz"}); failed != "zzz" {
		t.Errorf("failed part: got %q", failed)
	}
}

func TestLevelMatch(t *testing.T) {
	db := nestedDB(t)
	names := func(es []Entry, gs []string) string {
		var out []string
		for _, g := range gs {
			out = append(out, "["+strings.ReplaceAll(g, "\x00", "/")+"]")
		}
		for _, e := range es {
			out = append(out, e.Rec.Title)
		}
		return strings.Join(out, ",")
	}
	cases := []struct {
		level []string
		term  string
		want  string
	}{
		{[]string{""}, "wo", "[Work]"},          // top level only
		{[]string{""}, "lo", "loose"},           // top-level entry
		{[]string{""}, "gmail", ""},             // nothing deeper
		{[]string{"Work"}, "g", "github"},       // not gmail in Work/Email
		{[]string{"Work"}, "e", "[Work/Email]"}, // a group inside
		{[]string{""}, "rk", "[Work]"},          // substring fallback
	}
	for _, c := range cases {
		es, gs := levelMatch(db.Entries, c.level, c.term)
		if got := names(es, gs); got != c.want {
			t.Errorf("%v %q: got %q, want %q", c.level, c.term, got, c.want)
		}
	}
}
