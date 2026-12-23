package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// form edits one entry, or a new one, in the picker.
type form struct {
	id      string // the entry being edited, "" for a new entry
	inputs  []textinput.Model
	notes   textarea.Model
	focus   int // index into inputs, or len(inputs) for the notes
	orig    Change
	reveal  bool
	err     string
	discard bool // esc was pressed once with unsaved changes
}

// The single-line fields, in order.
var formLabels = []string{"title", "group", "username", "password", "url", "email"}

const pwField = 3

func newForm(id string, c Change, width, height int) *form {
	f := &form{id: id, orig: c}
	vals := []string{c.Title, c.Group, c.Username, c.Password, c.URL, c.Email}
	for i, v := range vals {
		in := textinput.New()
		in.Prompt = ""
		in.SetValue(v)
		in.CharLimit = 0
		if i == pwField {
			in.EchoMode = textinput.EchoPassword
			in.EchoCharacter = '•'
		}
		f.inputs = append(f.inputs, in)
	}
	f.notes = textarea.New()
	f.notes.ShowLineNumbers = false
	f.notes.Prompt = ""
	f.notes.CharLimit = 0
	f.notes.SetValue(c.Notes)
	f.notes.Blur()
	f.resize(width, height)
	f.setFocus(0)
	return f
}

func (f *form) resize(width, height int) {
	for i := range f.inputs {
		f.inputs[i].Width = max(width-12, 10)
	}
	f.notes.SetWidth(max(width-12, 10))
	// title, blank, six fields, notes label line, error, help
	f.notes.SetHeight(max(height-len(f.inputs)-5, 3))
}

func (f *form) setFocus(i int) tea.Cmd {
	n := len(f.inputs) + 1
	f.focus = (i%n + n) % n
	for j := range f.inputs {
		f.inputs[j].Blur()
	}
	f.notes.Blur()
	if f.focus == len(f.inputs) {
		return f.notes.Focus()
	}
	return f.inputs[f.focus].Focus()
}

func (f *form) change() Change {
	v := func(i int) string { return f.inputs[i].Value() }
	return Change{
		Title: strings.TrimSpace(v(0)), Group: strings.TrimSpace(v(1)),
		Username: v(2), Password: v(3), URL: strings.TrimSpace(v(4)),
		Email: strings.TrimSpace(v(5)), Notes: f.notes.Value(),
	}
}

func (f *form) dirty() bool { return f.change() != f.orig }

func (f *form) setReveal(on bool) {
	f.reveal = on
	if on {
		f.inputs[pwField].EchoMode = textinput.EchoNormal
	} else {
		f.inputs[pwField].EchoMode = textinput.EchoPassword
	}
}

// openForm starts editing the selected entry, or a new entry when add is
// set, placed in the group under the cursor.
func (m *model) openForm(add bool) tea.Cmd {
	if add {
		group := ""
		if r, ok := m.current(); ok && r.isGroup() {
			group = groupString(r.group.key)
		} else if ok {
			group = r.entry.Rec.Group
		} else {
			group = groupString(m.view)
		}
		m.form = newForm("", Change{Group: group}, m.width, m.height)
		return textinput.Blink
	}
	e, ok := m.selected()
	if !ok {
		return m.setStatus(false, "select an entry to edit")
	}
	switch {
	case e.Rec.Protected:
		return m.setStatus(false, "%s is protected in Password Safe", printable(e.Rec.Title))
	case e.Rec.Alias || e.Rec.Shortcut:
		return m.setStatus(false, "%s is an alias or shortcut; edit it in Password Safe", printable(e.Rec.Title))
	}
	m.form = newForm(e.ID, changeOf(e.Rec), m.width, m.height)
	return textinput.Blink
}

// groupString turns a tree key back into Password Safe's dotted group,
// escaping dots inside names.
func groupString(key string) string {
	if key == "" {
		return ""
	}
	parts := strings.Split(key, "\x00")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(p, ".", `\.`)
	}
	return strings.Join(parts, ".")
}

func (m *model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	f := m.form
	k, isKey := msg.(tea.KeyMsg)
	if !isKey {
		var cmd tea.Cmd
		if f.focus == len(f.inputs) {
			f.notes, cmd = f.notes.Update(msg)
		} else {
			f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
		}
		return m, cmd
	}
	if k.String() != "esc" {
		f.discard = false
	}
	inNotes := f.focus == len(f.inputs)
	switch k.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if f.dirty() && !f.discard {
			f.discard = true
			f.err = "unsaved changes: esc again to discard them, ctrl+s to save"
			return m, nil
		}
		m.form = nil
		return m, nil
	case "tab":
		return m, f.setFocus(f.focus + 1)
	case "shift+tab":
		return m, f.setFocus(f.focus - 1)
	case "down", "enter":
		if !inNotes {
			return m, f.setFocus(f.focus + 1)
		}
	case "up":
		if !inNotes {
			return m, f.setFocus(f.focus - 1)
		}
	case "ctrl+r":
		f.setReveal(!f.reveal)
		return m, nil
	case "ctrl+g":
		pw, err := generatePassword(20, true)
		if err != nil {
			f.err = err.Error()
			return m, nil
		}
		f.inputs[pwField].SetValue(pw)
		f.setReveal(true)
		return m, f.setFocus(pwField)
	case "ctrl+s":
		return m, m.saveForm()
	}
	var cmd tea.Cmd
	if inNotes {
		f.notes, cmd = f.notes.Update(msg)
	} else {
		f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
	}
	return m, cmd
}

// saveForm writes the form to the database and, when that works, closes
// the form with the cursor on the saved entry.
func (m *model) saveForm() tea.Cmd {
	f := m.form
	c := f.change()
	if f.id != "" && c == f.orig {
		m.form = nil
		return m.setStatus(true, "No changes")
	}
	id := f.id
	var err error
	if id == "" {
		id, err = m.db.Add(c)
	} else {
		err = m.db.Update(id, c)
	}
	if err != nil {
		f.err = err.Error()
		return nil
	}
	m.form = nil
	cacheTouch(m.db.Path, m.db.CacheFor)
	m.showEntry(id)
	verb := "Saved"
	if f.id == "" {
		verb = "Added"
	}
	return m.setStatus(true, "%s %s", verb, printable(c.Title))
}

// showEntry puts the cursor on an entry after the database changed:
// keeping the search when the entry still matches it, otherwise clearing
// the search and opening the groups around the entry.
func (m *model) showEntry(id string) {
	m.refilter()
	m.cursorToEntry(id)
	if r, ok := m.current(); ok && !r.isGroup() && r.entry.ID == id {
		return
	}
	for _, e := range m.db.Entries {
		if e.ID != id {
			continue
		}
		k := groupKey(e)
		if k != m.root && !isUnder(k, m.root) {
			m.root = ""
		}
		parts := strings.Split(k, "\x00")
		for i := range parts {
			m.expanded[strings.Join(parts[:i+1], "\x00")] = true
		}
	}
	m.input.SetValue("")
	m.refilter()
	m.cursorToEntry(id)
}

func (m *model) formView() string {
	f := m.form
	var b strings.Builder
	title := "Edit entry"
	if f.id == "" {
		title = "New entry"
	}
	b.WriteString(logo + stPrompt.Render(title) + "\n")
	b.WriteString(stRule.Render(strings.Repeat("─", m.width)) + "\n")
	for i, in := range f.inputs {
		label := stLabel.Render(formLabels[i])
		if i == f.focus {
			label = stSelected.Width(10).Render(formLabels[i])
		}
		b.WriteString(label + in.View() + "\n")
	}
	label := stLabel.Render("notes")
	if f.focus == len(f.inputs) {
		label = stSelected.Width(10).Render("notes")
	}
	notes := strings.Split(f.notes.View(), "\n")
	for i, l := range notes {
		if i == 0 {
			b.WriteString(label + l + "\n")
		} else {
			b.WriteString(strings.Repeat(" ", 10) + l + "\n")
		}
	}
	if f.err != "" {
		b.WriteString(stErr.Render(truncate(f.err, m.width)) + "\n")
	} else {
		b.WriteString(stMuted.Render(truncate(fmt.Sprintf("group: dots nest groups, as in Password Safe (%s)", "Work.Email"), m.width)) + "\n")
	}
	b.WriteString(stMuted.Render(truncate("tab next · ctrl+s save · ctrl+g generate password · ctrl+r show password · esc cancel", m.width)))
	return lipgloss.NewStyle().MaxHeight(m.height).Render(b.String())
}
