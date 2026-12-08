// Package picker is the list of saved sessions `exmd resume` shows: one row
// per session, the command that reopens it, when it was saved and how far it
// got. The caller builds the rows and does the opening; this package only
// chooses one, or deletes one when asked.
package picker

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/theme"
)

// now is the clock the relative age is measured with.
var now = time.Now

// Item is one saved session as the list shows it.
type Item struct {
	// File is the snapshot file exactly as it is on disk. It is never
	// drawn; it identifies the session when it is deleted or opened.
	File string
	// Command is the full command line that reopens the session. It is
	// what the row shows, made safe for the terminal when it is drawn.
	Command string
	// SavedAt is when the session was last written. The zero time means
	// it is not known (an unreadable snapshot), and no date is shown.
	SavedAt time.Time
	// WithOutput counts the blocks that kept output; Cursor is the 1-based
	// block the selection was on, or 0 when there was none.
	WithOutput int
	Cursor     int
	// Problem says why the session cannot be opened. Empty means it can.
	Problem string
}

// DeleteFunc removes the snapshot file of one session.
type DeleteFunc func(file string) error

// Model is the picker. It is done when a row is chosen or the user quits.
type Model struct {
	items  []Item
	cursor int
	offset int // first row shown; it only moves when the cursor leaves the window
	width  int
	height int
	theme  theme.Theme
	del    DeleteFunc
	status string
	// armed is the file of the row the first press of d is waiting on.
	armed  string
	chosen int
	quit   bool
}

// New builds the picker for items. del removes a session's snapshot file; a
// nil del turns the delete key off.
func New(items []Item, th theme.Theme, del DeleteFunc) Model {
	return Model{
		items:  items,
		theme:  th,
		del:    del,
		chosen: -1,
		width:  80,
		height: 24,
	}
}

// Chosen returns the session the user picked, if any.
func (m Model) Chosen() (Item, bool) {
	if m.chosen < 0 || m.chosen >= len(m.items) {
		return Item{}, false
	}
	return m.items[m.chosen], true
}

// Cancelled reports whether the user left without choosing.
func (m Model) Cancelled() bool { return m.quit && m.chosen < 0 }

func (m Model) Init() tea.Cmd { return nil }

// deletedMsg reports the outcome of a delete.
type deletedMsg struct {
	file string
	err  error
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.reveal()
		return m, nil

	case deletedMsg:
		return m.dropDeleted(msg), nil

	case tea.KeyPressMsg:
		// Any key other than the second d withdraws a pending delete.
		armed := m.armed
		m.armed, m.status = "", ""
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			m.quit = true
			return m, tea.Quit
		case "j", "down":
			m.cursor = min(m.cursor+1, max(0, len(m.items)-1))
		case "k", "up":
			m.cursor = max(m.cursor-1, 0)
		case "g", "home":
			m.cursor = 0
		case "G", "end":
			m.cursor = max(0, len(m.items)-1)
		case "enter":
			if len(m.items) == 0 {
				m.quit = true
				return m, tea.Quit
			}
			if it := m.items[m.cursor]; it.Problem != "" {
				m.status = "cannot open: " + termsafe.Visible(it.Problem)
				return m, nil
			}
			m.chosen = m.cursor
			return m, tea.Quit
		case "d":
			return m.pressDelete(armed)
		}
		m.reveal()
	}
	return m, nil
}

// pressDelete handles d. The first press arms the highlighted row and says
// so; the second, on the same row, asks for it to be deleted. The file is
// removed by the command this returns, never inside Update.
func (m Model) pressDelete(armed string) (tea.Model, tea.Cmd) {
	if m.del == nil || len(m.items) == 0 {
		return m, nil
	}
	it := m.items[m.cursor]
	if armed != it.File {
		m.armed = it.File
		m.status = "press d again to delete " + termsafe.Visible(it.Command)
		return m, nil
	}
	del := m.del
	return m, func() tea.Msg { return deletedMsg{file: it.File, err: del(it.File)} }
}

// dropDeleted removes the row of a deleted session and keeps the cursor on
// the row that takes its place.
func (m Model) dropDeleted(msg deletedMsg) Model {
	if msg.err != nil {
		m.status = "cannot delete: " + termsafe.Visible(msg.err.Error())
		return m
	}
	for i, it := range m.items {
		if it.File != msg.file {
			continue
		}
		m.items = append(append([]Item(nil), m.items[:i]...), m.items[i+1:]...)
		m.cursor = clamp(m.cursor, 0, max(0, len(m.items)-1))
		m.status = "session deleted"
		m.reveal()
		return m
	}
	return m
}

// visible is how many sessions fit: each takes two rows and a blank one, and
// the title, counter and hints take the rest.
func (m Model) visible() int {
	return max(1, (m.height-5)/3)
}

// reveal moves the window only as far as needed to keep the cursor in it, and
// keeps it inside the list. The cursor travels; the rows stay put.
func (m *Model) reveal() {
	visible := m.visible()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+visible {
		m.offset = m.cursor - visible + 1
	}
	m.offset = clamp(m.offset, 0, max(0, len(m.items)-visible))
}

func (m Model) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "exmd — saved sessions"
	return v
}

// frame renders the list: a title, the rows that fit, and the key hints.
func (m Model) frame() string {
	width := max(20, m.width)
	rows := []string{
		m.style(m.theme.Bright, true).Render(fit(" Saved sessions", width)),
		"",
	}
	if len(m.items) == 0 {
		rows = append(rows, m.style(m.theme.TextMuted, false).Render(fit("  no saved sessions", width)))
	}
	visible := m.visible()
	for i := m.offset; i < len(m.items) && i < m.offset+visible; i++ {
		rows = append(rows, m.itemRows(i, width)...)
		rows = append(rows, "")
	}
	if len(m.items) > visible {
		rows = append(rows, m.style(m.theme.TextMuted, false).
			Render(fit(fmt.Sprintf("  %d of %d", m.cursor+1, len(m.items)), width)))
	}
	hints := " j/k move · enter open · q quit"
	if m.del != nil {
		hints = " j/k move · enter open · d delete · q quit"
	}
	hintStyle := m.style(m.theme.TextMuted, false)
	if m.status != "" {
		hints = " " + m.status
		if m.armed != "" {
			hintStyle = m.style(m.theme.Warning, true)
		}
	}
	rows = append(rows, hintStyle.Render(fit(hints, width)))
	return strings.Join(rows, "\n")
}

// itemRows renders one session: its command, then when it was saved and how
// far it got, or the reason it cannot be opened.
func (m Model) itemRows(i, width int) []string {
	it := m.items[i]
	selected := i == m.cursor
	marker := "  "
	if selected {
		marker = "▌ "
	}
	command := marker + termsafe.Visible(it.Command)

	var parts []string
	if !it.SavedAt.IsZero() {
		parts = append(parts, fmt.Sprintf("saved %s (%s)", it.SavedAt.Local().Format("2006-01-02 15:04"), age(it.SavedAt)))
		if it.WithOutput > 0 || it.Cursor > 0 {
			parts = append(parts, fmt.Sprintf("%d block(s) with output", it.WithOutput))
		}
		if it.Cursor > 0 {
			parts = append(parts, fmt.Sprintf("cursor at block %d", it.Cursor))
		}
	}
	if it.Problem != "" {
		parts = append(parts, termsafe.Visible(it.Problem))
	}
	detail := "    " + strings.Join(parts, " · ")

	detailColor := m.theme.TextMuted
	if it.Problem != "" {
		detailColor = m.theme.Warning
	}
	return []string{
		m.style(m.theme.Text, selected).Render(fit(command, width)),
		m.style(detailColor, false).Render(fit(detail, width)),
	}
}

// style is a foreground on the canvas, bold for the row under the cursor.
func (m Model) style(c theme.Color, bold bool) lipgloss.Style {
	s := lipgloss.NewStyle().Foreground(lipgloss.Color(string(c)))
	if bold {
		s = s.Bold(true)
	}
	return s
}

// age is how long ago t was, in words.
func age(t time.Time) string {
	d := now().Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d.Minutes()), "minute") + " ago"
	case d < 24*time.Hour:
		return plural(int(d.Hours()), "hour") + " ago"
	default:
		return plural(int(d.Hours()/24), "day") + " ago"
	}
}

func plural(n int, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// fit cuts a plain line to width cells, marking what was cut.
func fit(s string, width int) string {
	return ansi.Truncate(s, width, "…")
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
