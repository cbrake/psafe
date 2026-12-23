package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The picker uses the terminal's own 16 ANSI colors so it follows the
// terminal theme (and with it the Omarchy theme).
var (
	stPrompt   = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true)
	stSelected = lipgloss.NewStyle().Foreground(lipgloss.Color("4")).Bold(true)
	stGroup    = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	stMuted    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	stLabel    = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Width(10)
	stOK       = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	stErr      = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	stRule     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	// stLogo matches the indigo of the [psafe] logo.
	stLogo = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#4d59ab", Dark: "#8f99e0"})
)

// logo is the [psafe] name shown at the top left of every screen.
var logo = stLogo.Render("[psafe]") + " "

type clearStatusMsg struct{ seq int }

// idleMsg arrives when the idle time has passed since key press number seq.
type idleMsg struct{ seq int }

type model struct {
	db       *DB
	input    textinput.Model
	matches  []Entry           // entries matching the search, best first
	rows     []row             // visible tree rows
	expanded map[string]bool   // groups opened while browsing
	toggled  map[string]bool   // groups opened (true) or closed during the current search
	groupHit map[string]bool   // groups whose names match the search
	ownUnder map[string]bool   // groups holding an entry that matches by itself
	shown    []Entry           // entries in the search tree: matches and matching groups' contents
	groups   []string          // groups matching the search, best first
	history  map[string]string // search text -> what was selected with it
	root     string            // key of the group shown as the top, "" for all
	view     string            // group the tree is drawn from: root, or "" for a "/" search
	scope    []string          // groups a path search resolved to
	noGroup  string            // the path part that matched no group
	cursor   int
	offset   int
	width    int
	height   int
	reveal   bool
	status   string
	statusOK bool
	seq      int
	timeout  time.Duration
	idle     time.Duration // close the picker after this long with no key pressed
	idleSeq  int
	idledOut bool
	form     *form // the entry being edited, or nil
	menu     *menu // the right-click menu, or nil

	lastClick   int // the row last clicked, to notice double clicks
	lastClickAt time.Time
	// clickToggled reports whether the last click opened or closed a group.
	clickToggled bool
}

// runTUI runs the picker. It closes itself after idle with no key pressed,
// so an unattended terminal does not keep the decrypted database on hand.
func runTUI(db *DB, query string, timeout, idle time.Duration) error {
	in := textinput.New()
	in.Prompt = logo + stPrompt.Render("> ")
	in.Placeholder = "search"
	in.SetValue(query)
	in.Focus()
	m := &model{db: db, input: in, timeout: timeout, idle: idle, expanded: map[string]bool{}, history: map[string]string{}, lastClick: -1}
	m.refilter()
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion()).Run()
	if err == nil && m.idledOut {
		fmt.Fprintf(os.Stderr, "psafe: closed after %s with no activity.\n", idle)
	}
	return err
}

func (m *model) Init() tea.Cmd { return tea.Batch(textinput.Blink, m.idleTimer()) }

// idleTimer starts the idle countdown again.
func (m *model) idleTimer() tea.Cmd {
	if m.idle <= 0 {
		return nil
	}
	m.idleSeq++
	seq := m.idleSeq
	return tea.Tick(m.idle, func(time.Time) tea.Msg { return idleMsg{seq} })
}

func (m *model) searching() bool { return strings.TrimSpace(m.input.Value()) != "" }

// refilter runs the search again and rebuilds the tree. Groups whose names
// match are listed closed, and the cursor starts on the best of them;
// without one, it starts on the best matching entry. Entries that match by
// themselves are shown inside open groups. Only the top group is searched.
func (m *model) refilter() {
	q := m.input.Value()
	m.view, m.scope, m.noGroup = m.root, nil, ""
	scoped := inGroup(m.db.Entries, m.root)
	if p, ok := parseSearch(q); ok {
		if p.absolute {
			m.view = ""
		}
		scoped = inGroup(m.db.Entries, m.view)
		keys, failed := resolvePath(scoped, m.view, p.parts)
		m.scope, m.noGroup = keys, failed
		var in []Entry
		for _, k := range keys {
			in = append(in, inGroup(scoped, k)...)
		}
		scoped = in
		q = p.term
	} else {
		q = p.term
	}
	// Groups a search may name: inside the path's groups, or inside the
	// pinned group.
	within := m.scope
	if within == nil && m.noGroup == "" {
		within = []string{m.view}
	}
	m.toggled = map[string]bool{}
	m.groupHit, m.ownUnder = map[string]bool{}, map[string]bool{}
	m.groups = nil
	_, isPath := parseSearch(m.input.Value())
	if strings.TrimSpace(q) == "" {
		m.matches, m.shown = scoped, scoped
	} else {
		if isPath {
			// After a "/", the text names something at that level, as in
			// a shell path: groups and entries directly inside whose
			// names start with it.
			m.matches, m.groups = levelMatch(scoped, within, strings.TrimSpace(q))
			for _, k := range m.groups {
				m.groupHit[k] = true
			}
		} else {
			m.matches = filterEntries(scoped, q, true)
			for _, k := range matchGroups(scoped, q) {
				for _, g := range within {
					if isUnder(k, g) {
						m.groups = append(m.groups, k)
						m.groupHit[k] = true
						break
					}
				}
			}
		}
		ids := map[string]bool{}
		m.shown = nil
		for _, e := range m.matches {
			ids[e.ID] = true
			m.shown = append(m.shown, e)
			parts := splitGroup(e.Rec.Group)
			for i := range parts {
				m.ownUnder[strings.Join(parts[:i+1], "\x00")] = true
			}
		}
		for _, e := range scoped {
			if !ids[e.ID] && m.underHit(groupKey(e)) {
				ids[e.ID] = true
				m.shown = append(m.shown, e)
			}
		}
	}
	m.rebuild()
	m.cursor, m.offset = 0, 0
	switch {
	case len(m.groups) > 0:
		m.cursorToGroup(m.groups[0])
	case strings.TrimSpace(q) != "" && len(m.matches) > 0:
		m.cursorToEntry(m.matches[0].ID)
	case len(m.scope) > 0:
		m.cursorToGroup(m.scope[0])
	}
	m.reveal = false
}

// searchChanged runs the search after its text changes. Shortening the
// text (backspace, or esc to clear it) puts the cursor back on what was
// selected the last time the search read the same, if it is still shown.
func (m *model) searchChanged(before string) {
	m.history[before] = m.selection()
	m.refilter()
	after := m.input.Value()
	if len(after) < len(before) {
		if sel, ok := m.history[after]; ok {
			m.selectKey(sel)
		}
	}
}

// selection names the row under the cursor: "g" plus a group key, or "e"
// plus an entry ID.
func (m *model) selection() string {
	r, ok := m.current()
	switch {
	case !ok:
		return ""
	case r.isGroup():
		return "g" + r.group.key
	}
	return "e" + r.entry.ID
}

// selectKey moves the cursor to a row named by selection, if it is shown.
func (m *model) selectKey(sel string) {
	for i, r := range m.rows {
		if (r.isGroup() && sel == "g"+r.group.key) || (!r.isGroup() && sel == "e"+r.entry.ID) {
			m.cursor = i
			m.move(0)
			return
		}
	}
}

// underHit reports whether a group is, or is inside, a matching group.
func (m *model) underHit(key string) bool {
	for k := key; k != ""; {
		if m.groupHit[k] {
			return true
		}
		i := strings.LastIndex(k, "\x00")
		if i < 0 {
			break
		}
		k = k[:i]
	}
	return false
}

// groupKey is the tree key of an entry's group.
func groupKey(e Entry) string { return strings.Join(splitGroup(e.Rec.Group), "\x00") }

func (m *model) rebuild() {
	open := func(n *treeNode) bool { return m.expanded[n.key] }
	if m.searching() {
		// A matching group starts closed, unless it holds an entry that
		// matches by itself.
		open = func(n *treeNode) bool { return m.isOpen(n.key) }
	}
	n := buildTree(m.shown)
	if m.view != "" {
		for _, p := range strings.Split(m.view, "\x00") {
			if n = n.children[p]; n == nil {
				m.rows = nil
				return
			}
		}
	}
	m.rows = flatten(n, 0, open, nil)
}

// setRoot shows a group as the top of the tree, or the whole database for
// "". The search is cleared, and the cursor lands on focus when it is
// still visible.
func (m *model) setRoot(key, focus string) {
	m.root = key
	m.history = map[string]string{}
	m.input.SetValue("")
	m.refilter()
	if focus != "" {
		m.cursorToGroup(focus)
	}
}

// rootUp shows the parent of the top group, keeping the cursor on the group
// that was the top.
func (m *model) rootUp() {
	old := m.root
	parent := ""
	if i := strings.LastIndex(old, "\x00"); i >= 0 {
		parent = old[:i]
	}
	m.expanded[old] = true
	m.setRoot(parent, old)
}

func (m *model) cursorToEntry(id string) {
	for i, r := range m.rows {
		if !r.isGroup() && r.entry.ID == id {
			m.cursor = i
			m.move(0)
			return
		}
	}
}

func (m *model) cursorToGroup(key string) {
	for i, r := range m.rows {
		if r.isGroup() && r.group.key == key {
			m.cursor = i
			m.move(0)
			return
		}
	}
}

func (m *model) current() (row, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return row{}, false
	}
	return m.rows[m.cursor], true
}

func (m *model) selected() (Entry, bool) {
	r, ok := m.current()
	if !ok || r.isGroup() {
		return Entry{}, false
	}
	return r.entry, true
}

// setOpen opens or closes the group under the cursor. Closing on an entry
// or a closed group moves the cursor up to its parent group.
func (m *model) setOpen(open bool) {
	r, ok := m.current()
	if !ok {
		return
	}
	set := func(key string, v bool) {
		if m.searching() {
			m.toggled[key] = v
		} else {
			m.expanded[key] = v
		}
		m.rebuild()
		m.cursorToGroup(key)
	}
	if open {
		if r.isGroup() && !r.expanded {
			// Open one level: the groups inside start closed.
			for _, k := range m.subgroups(r.group.key) {
				if m.searching() {
					m.toggled[k] = false
				} else {
					m.expanded[k] = false
				}
			}
			set(r.group.key, true)
		}
		return
	}
	if r.isGroup() && r.expanded {
		set(r.group.key, false)
		return
	}
	for i := m.cursor - 1; i >= 0; i-- {
		if m.rows[i].isGroup() && m.rows[i].depth < r.depth {
			m.cursor = i
			m.move(0)
			return
		}
	}
}

// subgroups lists the keys of every group below key.
func (m *model) subgroups(key string) []string {
	n := buildTree(m.shown)
	for _, p := range strings.Split(key, "\x00") {
		if n = n.children[p]; n == nil {
			return nil
		}
	}
	var keys []string
	var walk func(*treeNode)
	walk = func(n *treeNode) {
		for _, c := range n.children {
			keys = append(keys, c.key)
			walk(c)
		}
	}
	walk(n)
	return keys
}

// isOpen reports whether a group is shown open.
func (m *model) isOpen(key string) bool {
	if m.searching() {
		if v, ok := m.toggled[key]; ok {
			return v
		}
		return !m.groupHit[key] || m.ownUnder[key]
	}
	return m.expanded[key]
}

// toggleAll opens a group and every group inside it or, when they are all
// open already, closes them all. It starts at the group under the cursor,
// else the group at the top, else the whole tree.
func (m *model) toggleAll() {
	key := ""
	if r, ok := m.current(); ok && r.isGroup() {
		key = r.group.key
	} else {
		key = m.view
	}
	n := buildTree(m.shown)
	if key != "" {
		for _, p := range strings.Split(key, "\x00") {
			if n = n.children[p]; n == nil {
				return
			}
		}
	}
	var keys []string
	var walk func(*treeNode)
	walk = func(n *treeNode) {
		if n.key != "" && n.key != m.view {
			keys = append(keys, n.key)
		}
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(n)
	open := false
	for _, k := range keys {
		if !m.isOpen(k) {
			open = true
			break
		}
	}
	for _, k := range keys {
		if m.searching() {
			m.toggled[k] = open
		} else {
			m.expanded[k] = open
		}
	}
	cur, _ := m.current()
	m.rebuild()
	switch {
	case cur.isGroup():
		m.cursorToGroup(cur.group.key)
	case cur.entry.ID != "":
		m.cursorToEntry(cur.entry.ID)
		if r, ok := m.current(); !ok || r.isGroup() || r.entry.ID != cur.entry.ID {
			// The entry is now hidden: move to the outermost closed group
			// that holds it.
			parts := splitGroup(cur.entry.Rec.Group)
			for i := range parts {
				k := strings.Join(parts[:i+1], "\x00")
				if k != m.view && !m.isOpen(k) {
					m.cursorToGroup(k)
					break
				}
			}
		}
	}
}

// detailLines is the height of the detail pane below the list.
const detailLines = 8

func (m *model) listHeight() int {
	// prompt, rule, rule, detail pane, status line
	return max(m.height-detailLines-4, 3)
}

func (m *model) move(d int) {
	m.cursor = min(max(m.cursor+d, 0), max(len(m.rows)-1, 0))
	h := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	} else if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
	m.reveal = false
}

func (m *model) setStatus(ok bool, format string, a ...any) tea.Cmd {
	m.seq++
	m.status, m.statusOK = fmt.Sprintf(format, a...), ok
	seq := m.seq
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return clearStatusMsg{seq} })
}

// copyField copies a field of the selected entry and reports the result.
func (m *model) copyField(field string) (bool, tea.Cmd) {
	e, ok := m.selected()
	if !ok {
		return false, nil
	}
	v, _ := e.Field(field)
	if v == "" {
		return false, m.setStatus(false, "%s has no %s", printable(e.Rec.Title), field)
	}
	if err := copyToClipboard(v, m.timeout); err != nil {
		return false, m.setStatus(false, "%v", err)
	}
	// Using the picker counts as a use of the cached password.
	cacheTouch(m.db.Path, m.db.CacheFor)
	msg := "Copied " + field + " of " + printable(e.Rec.Title)
	if m.timeout > 0 {
		msg += fmt.Sprintf(" (clears in %ds)", int(m.timeout.Seconds()))
	}
	return true, m.setStatus(true, "%s", msg)
}

// Update handles a message. Every key press restarts the idle countdown.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case idleMsg:
		if msg.seq == m.idleSeq {
			m.idledOut = true
			return m, tea.Quit
		}
		return m, nil
	case tea.KeyMsg:
		if m.menu != nil && m.form == nil {
			_, cmd := m.updateMenu(msg)
			return m, tea.Batch(cmd, m.idleTimer())
		}
		_, cmd := m.update(msg)
		return m, tea.Batch(cmd, m.idleTimer())
	case tea.MouseMsg:
		if m.menu != nil && m.form == nil {
			_, cmd := m.updateMenu(msg)
			return m, tea.Batch(cmd, m.idleTimer())
		}
		if msg.Action == tea.MouseActionMotion {
			return m, nil
		}
		return m, tea.Batch(m.mouse(msg), m.idleTimer())
	}
	return m.update(msg)
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ws, ok := msg.(tea.WindowSizeMsg); ok && m.form != nil {
		m.form.resize(ws.Width, ws.Height)
	}
	if _, ok := msg.(tea.WindowSizeMsg); !ok && m.form != nil {
		if _, ok := msg.(clearStatusMsg); !ok {
			return m.updateForm(msg)
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.Width = max(msg.Width-lipgloss.Width(m.input.Prompt)-2, 10)
		m.move(0)
		return m, nil
	case clearStatusMsg:
		if msg.seq == m.seq {
			m.status = ""
		}
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			switch {
			case m.input.Value() != "":
				before := m.input.Value()
				m.input.SetValue("")
				m.searchChanged(before)
			case m.root != "":
				m.rootUp()
			default:
				return m, tea.Quit
			}
			return m, nil
		case "ctrl+t":
			// Show the group under the cursor (or the entry's group) as the
			// top of the tree.
			if r, ok := m.current(); ok {
				key := ""
				if r.isGroup() {
					key = r.group.key
				} else {
					key = groupKey(r.entry)
				}
				if key != "" && key != m.root {
					m.setRoot(key, "")
				}
			}
			return m, nil
		case "up", "ctrl+p", "ctrl+k":
			m.move(-1)
			return m, nil
		case "down", "ctrl+n", "ctrl+j", "tab":
			m.move(1)
			return m, nil
		case "pgup", "ctrl+b":
			m.move(-m.listHeight())
			return m, nil
		case "pgdown", "ctrl+f":
			m.move(m.listHeight())
			return m, nil
		case "right", "left":
			// Arrows open and close groups when not searching; while
			// searching they move within the search text.
			if !m.searching() {
				m.setOpen(msg.String() == "right")
				return m, nil
			}
		case "enter":
			if r, ok := m.current(); ok && r.isGroup() {
				m.setOpen(!r.expanded)
				return m, nil
			}
			_, cmd := m.copyField("password")
			return m, cmd
		case "ctrl+y":
			_, cmd := m.copyField("password")
			return m, cmd
		case "ctrl+u":
			_, cmd := m.copyField("username")
			return m, cmd
		case "ctrl+l":
			_, cmd := m.copyField("url")
			return m, cmd
		case "ctrl+o":
			e, ok := m.selected()
			if !ok {
				return m, nil
			}
			if err := openURL(e.Rec.URL); err != nil {
				return m, m.setStatus(false, "%v", err)
			}
			return m, m.setStatus(true, "Opened %s", printable(e.Rec.URL))
		case "ctrl+r":
			m.reveal = !m.reveal
			return m, nil
		case "ctrl+a":
			return m, m.openForm(true)
		case "ctrl+x", "f2":
			return m, m.openForm(false)
		case "ctrl+e":
			m.toggleAll()
			return m, nil
		}
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.searchChanged(before)
	}
	return m, cmd
}

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.form != nil {
		return m.formView()
	}
	if m.menu != nil {
		return m.overlayMenu(m.listView())
	}
	return m.listView()
}

func (m *model) listView() string {
	var b strings.Builder
	counts := fmt.Sprintf("%d/%d", len(m.matches), len(inGroup(m.db.Entries, m.view)))
	if len(m.groups) > 0 {
		noun := "groups"
		if len(m.groups) == 1 {
			noun = "group"
		}
		counts = fmt.Sprintf("%d %s · %s", len(m.groups), noun, counts)
	}
	count := stMuted.Render(counts)
	b.WriteString(m.input.View())
	b.WriteString("\n")
	crumb := ""
	switch {
	case m.noGroup != "":
		crumb = stErr.Render(truncate(printable("no group matches “"+m.noGroup+"”"), m.width/2)) + " "
	case len(m.scope) > 0:
		labels := make([]string, len(m.scope))
		for i, k := range m.scope {
			labels[i] = strings.ReplaceAll(k, "\x00", " › ")
			if k == "" {
				labels[i] = "/"
			}
		}
		crumb = stGroup.Render(truncate(printable(strings.Join(labels, ", ")), m.width/2)) + " "
	case m.root != "":
		crumb = stGroup.Render(truncate(printable(strings.ReplaceAll(m.root, "\x00", " › ")), m.width/2)) + " "
	}
	rule := stRule.Render(strings.Repeat("─", max(m.width-lipgloss.Width(crumb)-lipgloss.Width(count)-1, 0)))
	b.WriteString(crumb + rule + " " + count + "\n")

	h := m.listHeight()
	for i := m.offset; i < m.offset+h; i++ {
		if i >= len(m.rows) {
			b.WriteString("\n")
			continue
		}
		b.WriteString(m.rowView(m.rows[i], i == m.cursor) + "\n")
	}

	b.WriteString(stRule.Render(strings.Repeat("─", m.width)) + "\n")
	b.WriteString(m.detailView())

	switch {
	case m.status != "" && m.statusOK:
		b.WriteString(stOK.Render(m.status))
	case m.status != "":
		b.WriteString(stErr.Render(m.status))
	case m.searching():
		b.WriteString(stMuted.Render(truncate("enter copy · ^x edit · ^a add · ^t top · ^u user · ^l url · esc clear", m.width)))
	case m.root != "":
		b.WriteString(stMuted.Render(truncate("enter copy · ^x edit · ^a add · →/← open · ^e all · ^t top · ^u user · esc up", m.width)))
	default:
		b.WriteString(stMuted.Render(truncate("enter copy · ^x edit · ^a add · →/← open · ^e all · ^t top · ^u user · esc quit", m.width)))
	}
	return b.String()
}

func (m *model) rowView(r row, sel bool) string {
	indent := strings.Repeat("  ", r.depth)
	mark := "  "
	if sel {
		mark = stSelected.Render("▌ ")
	}
	avail := m.width - 2 - len(indent)
	if r.isGroup() {
		icon := "▸ "
		if r.expanded {
			icon = "▾ "
		}
		name := truncate(printable(r.group.name), avail-2-6)
		cnt := stMuted.Render(fmt.Sprintf(" %d", r.group.count))
		if sel {
			return mark + indent + stSelected.Render(icon+name) + cnt
		}
		return mark + indent + stGroup.Render(icon+name) + cnt
	}
	title := "  " + printable(r.entry.Rec.Title)
	user := ""
	if r.entry.Rec.Username != "" {
		user = "  " + printable(r.entry.Rec.Username)
	}
	if lipgloss.Width(title) > avail {
		title, user = truncate(title, avail), ""
	} else if lipgloss.Width(title+user) > avail {
		user = truncate(user, avail-lipgloss.Width(title))
	}
	if sel {
		return mark + indent + stSelected.Render(title) + stMuted.Render(user)
	}
	return mark + indent + title + stMuted.Render(user)
}

// detailView renders the row under the cursor in exactly detailLines lines.
func (m *model) detailView() string {
	lines := make([]string, 0, detailLines)
	add := func(label, v string) {
		if v != "" {
			lines = append(lines, stLabel.Render(label)+truncate(printable(v), m.width-10))
		}
	}
	// secret shows a field only while revealed.
	secret := func(label, v string) {
		if v != "" && !m.reveal {
			lines = append(lines, stLabel.Render(label)+stMuted.Render("•••••••• (^r to show)"))
			return
		}
		add(label, v)
	}
	r, ok := m.current()
	switch {
	case ok && r.isGroup():
		add("group", strings.ReplaceAll(r.group.key, "\x00", " › "))
		add("entries", fmt.Sprint(r.group.count))
	case ok:
		e := r.entry
		add("title", e.Rec.Title)
		add("group", groupLabel(e.Rec.Group))
		add("username", e.Rec.Username)
		secret("password", e.Rec.Password)
		add("url", e.Rec.URL)
		add("email", e.Rec.Email)
		if n := strings.TrimSpace(e.Rec.Notes); n != "" && !m.reveal {
			secret("notes", n)
		} else if n != "" {
			for i, l := range strings.Split(n, "\n") {
				label := ""
				if i == 0 {
					label = "notes"
				}
				lines = append(lines, stLabel.Render(label)+truncate(printable(l), m.width-10))
			}
		}
	}
	if len(lines) > detailLines {
		lines = lines[:detailLines]
		lines[detailLines-1] = stLabel.Render("") + stMuted.Render("… (psafe show for the full entry)")
	}
	for len(lines) < detailLines {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n") + "\n"
}

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
