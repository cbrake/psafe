package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// A right click on a row opens a menu of the actions for it at the
// pointer. Each item runs the same code as its key.

type menuItem struct {
	label string
	key   tea.KeyType // the key the item stands for
	hint  string
}

type menu struct {
	x, y   int
	items  []menuItem
	cursor int
}

func (m *model) openMenu(x, y int) {
	r, ok := m.current()
	if !ok {
		return
	}
	var items []menuItem
	if r.isGroup() {
		open := "Open"
		if r.expanded {
			open = "Close"
		}
		items = []menuItem{
			{open, tea.KeyEnter, "enter"},
			{"Expand/collapse all", tea.KeyCtrlE, "^e"},
			{"Group to top", tea.KeyCtrlT, "^t"},
			{"Add entry here", tea.KeyCtrlA, "^a"},
		}
	} else {
		e := r.entry
		items = []menuItem{{"Copy password", tea.KeyCtrlY, "^y"}}
		if e.Rec.Username != "" {
			items = append(items, menuItem{"Copy username", tea.KeyCtrlU, "^u"})
		}
		if e.Rec.URL != "" {
			items = append(items,
				menuItem{"Copy URL", tea.KeyCtrlL, "^l"},
				menuItem{"Open URL", tea.KeyCtrlO, "^o"})
		}
		show := "Show password"
		if m.reveal {
			show = "Hide password"
		}
		items = append(items,
			menuItem{show, tea.KeyCtrlR, "^r"},
			menuItem{"Edit", tea.KeyCtrlX, "^x"},
			menuItem{"Add entry here", tea.KeyCtrlA, "^a"},
			menuItem{"Group to top", tea.KeyCtrlT, "^t"})
	}
	m.menu = &menu{x: x, y: y, items: items}
}

// menuBox renders the menu and returns it with its size.
func (m *model) menuBox() (lines []string, w, h int) {
	mu := m.menu
	lw, hw := 0, 0
	for _, it := range mu.items {
		lw = max(lw, len(it.label))
		hw = max(hw, len(it.hint))
	}
	var rows []string
	for i, it := range mu.items {
		text := " " + it.label + strings.Repeat(" ", lw-len(it.label)+2) + stMuted.Render(it.hint) + strings.Repeat(" ", hw-len(it.hint)) + " "
		if i == mu.cursor {
			text = stSelected.Render(" " + it.label + strings.Repeat(" ", lw-len(it.label)+2) + it.hint + strings.Repeat(" ", hw-len(it.hint)) + " ")
		}
		rows = append(rows, text)
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).Render(strings.Join(rows, "\n"))
	lines = strings.Split(box, "\n")
	return lines, ansi.StringWidth(lines[0]), len(lines)
}

// menuOrigin places the menu at the pointer, moved in to fit the screen.
func (m *model) menuOrigin(w, h int) (int, int) {
	x, y := m.menu.x, m.menu.y+1
	if x+w > m.width {
		x = max(m.width-w, 0)
	}
	if y+h > m.height {
		y = max(m.menu.y-h, 0)
	}
	return x, y
}

// overlayMenu draws the menu over the picker's view.
func (m *model) overlayMenu(view string) string {
	box, w, h := m.menuBox()
	x, y := m.menuOrigin(w, h)
	lines := strings.Split(view, "\n")
	for len(lines) < y+h {
		lines = append(lines, "")
	}
	for i, b := range box {
		l := lines[y+i]
		left := ansi.Truncate(l, x, "")
		if pad := x - ansi.StringWidth(left); pad > 0 {
			left += strings.Repeat(" ", pad)
		}
		lines[y+i] = left + b + ansi.TruncateLeft(l, x+w, "")
	}
	return strings.Join(lines, "\n")
}

// menuItemAt returns the item under a screen position, or -1.
func (m *model) menuItemAt(px, py int) int {
	_, w, h := m.menuBox()
	x, y := m.menuOrigin(w, h)
	i := py - y - 1 // the top border
	if px <= x || px >= x+w-1 || i < 0 || i >= len(m.menu.items) {
		return -1
	}
	return i
}

func (m *model) runMenuItem(i int) (tea.Model, tea.Cmd) {
	it := m.menu.items[i]
	m.menu = nil
	return m.update(tea.KeyMsg{Type: it.key})
}

func (m *model) updateMenu(msg tea.Msg) (tea.Model, tea.Cmd) {
	mu := m.menu
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "ctrl+p", "k", "shift+tab":
			mu.cursor = (mu.cursor + len(mu.items) - 1) % len(mu.items)
		case "down", "ctrl+n", "j", "tab":
			mu.cursor = (mu.cursor + 1) % len(mu.items)
		case "enter":
			return m.runMenuItem(mu.cursor)
		case "ctrl+c":
			return m, tea.Quit
		default:
			m.menu = nil
		}
	case tea.MouseMsg:
		i := m.menuItemAt(msg.X, msg.Y)
		switch {
		case msg.Action == tea.MouseActionMotion:
			if i >= 0 {
				mu.cursor = i
			}
		case msg.Action != tea.MouseActionPress:
		case msg.Button == tea.MouseButtonLeft && i >= 0:
			return m.runMenuItem(i)
		case msg.Button == tea.MouseButtonRight:
			// A right click elsewhere opens the menu there instead.
			m.menu = nil
			m.mouse(msg)
		default:
			m.menu = nil
		}
	}
	return m, nil
}
