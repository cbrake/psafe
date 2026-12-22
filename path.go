package main

import (
	"sort"
	"strings"

	"github.com/sahilm/fuzzy"
)

// A search can start with a group path, the way a shell path names a
// directory:
//
//	work/em/gm   search for "gm" in the group under Work starting with "em"
//	work/        everything in Work
//	/home/bank   start from the top of the database, even with a group pinned
//
// Each part before the last "/" picks the groups at that level whose name
// starts with it (letter case ignored), falling back to a fuzzy match when
// none does. The text after the last "/" names the groups and entries
// directly inside them whose names start with it, so "/custom" finds the
// top-level group Customer and nothing deeper. "\/" searches for a literal
// slash.

type searchPath struct {
	absolute bool     // started with "/"
	parts    []string // group parts, outermost first
	term     string   // what to search for inside the groups
}

// parseSearch splits a search into a group path and a term. ok is false
// when the search has no path; term then holds the search with "\/"
// turned into "/".
func parseSearch(q string) (p searchPath, ok bool) {
	var segs []string
	var cur strings.Builder
	for i := 0; i < len(q); i++ {
		switch {
		case q[i] == '\\' && i+1 < len(q) && q[i+1] == '/':
			cur.WriteByte('/')
			i++
		case q[i] == '/':
			segs = append(segs, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(q[i])
		}
	}
	if len(segs) == 0 {
		return searchPath{term: cur.String()}, false
	}
	p.term = cur.String()
	if strings.TrimSpace(segs[0]) == "" {
		p.absolute = true
	}
	for _, s := range segs {
		if s = strings.TrimSpace(s); s != "" {
			p.parts = append(p.parts, s)
		}
	}
	return p, true
}

// resolvePath finds the groups a path names, starting from the group base
// ("" for the top), in tree order. failed is the first part that matched
// no group.
func resolvePath(entries []Entry, base string, parts []string) (keys []string, failed string) {
	root := buildTree(entries)
	n := root
	if base != "" {
		for _, p := range strings.Split(base, "\x00") {
			if n = n.children[p]; n == nil {
				return nil, ""
			}
		}
	}
	level := []*treeNode{n}
	for _, part := range parts {
		var next []*treeNode
		lp := strings.ToLower(part)
		for _, g := range level {
			for _, c := range sortedChildren(g) {
				if strings.HasPrefix(strings.ToLower(c.name), lp) {
					next = append(next, c)
				}
			}
		}
		if len(next) == 0 {
			for _, g := range level {
				kids := sortedChildren(g)
				names := make([]string, len(kids))
				for i, c := range kids {
					names[i] = c.name
				}
				for _, mt := range fuzzy.Find(part, names) {
					next = append(next, kids[mt.Index])
				}
			}
		}
		if len(next) == 0 {
			return nil, part
		}
		level = next
	}
	for _, g := range level {
		keys = append(keys, g.key)
	}
	return keys, ""
}

func sortedChildren(n *treeNode) []*treeNode {
	out := make([]*treeNode, 0, len(n.children))
	for _, c := range n.children {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	return out
}

// inGroup keeps the entries inside group key ("" keeps all).
func inGroup(es []Entry, key string) []Entry {
	if key == "" {
		return es
	}
	var out []Entry
	for _, e := range es {
		if k := groupKey(e); k == key || strings.HasPrefix(k, key+"\x00") {
			out = append(out, e)
		}
	}
	return out
}

// isUnder reports whether group k is strictly inside group g.
func isUnder(k, g string) bool { return g == "" && k != "" || strings.HasPrefix(k, g+"\x00") }

// levelMatch finds the groups and entries directly inside the groups in
// level whose names start with term, ignoring letter case. When none does,
// names containing term match instead.
func levelMatch(entries []Entry, level []string, term string) (matches []Entry, groups []string) {
	lt := strings.ToLower(term)
	tree := buildTree(entries)
	find := func(has func(string) bool) {
		for _, g := range level {
			n := tree
			if g != "" {
				for _, p := range strings.Split(g, "\x00") {
					if n = n.children[p]; n == nil {
						break
					}
				}
			}
			if n == nil {
				continue
			}
			for _, c := range sortedChildren(n) {
				if has(strings.ToLower(c.name)) {
					groups = append(groups, c.key)
				}
			}
			for _, e := range n.entries {
				if has(strings.ToLower(e.Rec.Title)) {
					matches = append(matches, e)
				}
			}
		}
	}
	find(func(name string) bool { return strings.HasPrefix(name, lt) })
	if len(matches) == 0 && len(groups) == 0 {
		find(func(name string) bool { return strings.Contains(name, lt) })
	}
	return matches, groups
}
