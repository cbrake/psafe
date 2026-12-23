package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Mouse support in the picker:
//
//   - the wheel moves the selection;
//   - a click selects a row; clicking a group's ▸/▾ marker, or clicking a
//     group that is already selected, opens or closes it;
//   - a double click on an entry copies its password, like enter;
//   - a right click opens a menu of the row's actions (menu.go);
//   - in the edit form, a click moves to the field clicked.
//
// While the picker captures the mouse, hold shift to select text with the
// terminal as usual.

// listTop is the screen line of the first list row: below the search line
// and the rule.
const listTop = 2

// doubleClick is the longest gap between the clicks of a double click.
const doubleClick = 400 * time.Millisecond

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.form != nil {
		return m.formMouse(msg)
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.move(-3)
		return nil
	case tea.MouseButtonWheelDown:
		m.move(3)
		return nil
	}
	right := msg.Button == tea.MouseButtonRight
	if (msg.Button != tea.MouseButtonLeft && !right) || msg.Action != tea.MouseActionPress {
		return nil
	}
	line := msg.Y - listTop
	if line < 0 || line >= m.listHeight() || m.offset+line >= len(m.rows) {
		return nil
	}
	i := m.offset + line
	r := m.rows[i]
	if right {
		m.cursor = i
		m.move(0)
		m.lastClick = -1
		m.openMenu(msg.X, msg.Y)
		return nil
	}
	now := time.Now()
	double := i == m.lastClick && now.Sub(m.lastClickAt) < doubleClick
	m.lastClick, m.lastClickAt = i, now
	wasSelected := i == m.cursor
	m.cursor = i
	m.move(0)

	if r.isGroup() {
		// A click opens a closed group. An open group closes on a click on
		// its marker, which sits after the selection bar and the indent, or
		// once it is selected. The second click of a double click does
		// nothing when the first opened or closed the group.
		marker := 2 + 2*r.depth
		if double && m.clickToggled {
			m.lastClick = -1
			return nil
		}
		m.clickToggled = !r.expanded || (msg.X >= marker && msg.X <= marker+1) || wasSelected
		if m.clickToggled {
			m.setOpen(!r.expanded)
		}
		return nil
	}
	if double {
		m.lastClick = -1
		_, cmd := m.copyField("password")
		return cmd
	}
	return nil
}

// formMouse moves the form's focus to the field clicked.
func (m *model) formMouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Button != tea.MouseButtonLeft || msg.Action != tea.MouseActionPress {
		return nil
	}
	// The title and a rule come first, then one line per field, then the
	// notes.
	f := m.form
	line := msg.Y - 2
	switch {
	case line < 0:
		return nil
	case line < len(f.inputs):
		return f.setFocus(line)
	case line < len(f.inputs)+f.notes.Height():
		return f.setFocus(len(f.inputs))
	}
	return nil
}
