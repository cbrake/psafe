package main

import (
	"sort"
	"strings"
)

// Password Safe nests groups with dots: "Work.Email" is the group Email
// inside Work. A dot escaped as "\." is part of a group name.

// splitGroup splits a group into its nested parts.
func splitGroup(g string) []string {
	if g == "" {
		return nil
	}
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(g); i++ {
		switch {
		case g[i] == '\\' && i+1 < len(g) && g[i+1] == '.':
			cur.WriteByte('.')
			i++
		case g[i] == '.':
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(g[i])
		}
	}
	return append(parts, cur.String())
}

// groupLabel shows a group path for people: "Work › Email".
func groupLabel(g string) string {
	return strings.Join(splitGroup(g), " › ")
}

type treeNode struct {
	name     string
	key      string // the nested parts joined by "\x00", unique per group
	children map[string]*treeNode
	entries  []Entry
	count    int // entries in this group and every group below it
}

func newTreeNode(name, key string) *treeNode {
	return &treeNode{name: name, key: key, children: map[string]*treeNode{}}
}

func buildTree(entries []Entry) *treeNode {
	root := newTreeNode("", "")
	for _, e := range entries {
		n := root
		n.count++
		for _, p := range splitGroup(e.Rec.Group) {
			c, ok := n.children[p]
			if !ok {
				key := p
				if n.key != "" {
					key = n.key + "\x00" + p
				}
				c = newTreeNode(p, key)
				n.children[p] = c
			}
			n = c
			n.count++
		}
		n.entries = append(n.entries, e)
	}
	return root
}

// row is one line of the tree: a group or an entry.
type row struct {
	depth    int
	group    *treeNode // set for group rows
	entry    Entry     // set for entry rows
	expanded bool
}

func (r row) isGroup() bool { return r.group != nil }

// flatten lists the visible rows: groups first, then entries, each sorted
// by name. A group's contents are shown when open reports it expanded.
func flatten(n *treeNode, depth int, open func(*treeNode) bool, out []row) []row {
	names := make([]string, 0, len(n.children))
	for k := range n.children {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	for _, k := range names {
		c := n.children[k]
		ex := open(c)
		out = append(out, row{depth: depth, group: c, expanded: ex})
		if ex {
			out = flatten(c, depth+1, open, out)
		}
	}
	es := append([]Entry(nil), n.entries...)
	sort.Slice(es, func(i, j int) bool { return strings.ToLower(es[i].Rec.Title) < strings.ToLower(es[j].Rec.Title) })
	for _, e := range es {
		out = append(out, row{depth: depth, entry: e})
	}
	return out
}

// matchGroups returns the keys of the groups, among those holding entries,
// whose path matches every term of query and whose own name matches at least
// one, best first. Between equal matches the shallower group comes first.
func matchGroups(entries []Entry, query string) []string {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var keys []string
	for _, e := range entries {
		parts := splitGroup(e.Rec.Group)
		for i := range parts {
			k := strings.Join(parts[:i+1], "\x00")
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	hay := make([]string, len(keys))
	for i, k := range keys {
		hay[i] = strings.ReplaceAll(k, "\x00", " ")
	}
	type hit struct {
		key          string
		score, depth int
	}
	var hits []hit
	for _, r := range rank(hay, terms) {
		k := keys[r.index]
		parts := strings.Split(k, "\x00")
		// The group's own name must match, so a search for "work" finds
		// Work, not every group inside it.
		if !matchesAny(parts[len(parts)-1], terms) {
			continue
		}
		hits = append(hits, hit{k, r.score, len(parts)})
	}
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].depth < hits[b].depth
	})
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.key
	}
	return out
}
