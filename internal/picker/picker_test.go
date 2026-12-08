package picker

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/theme"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	default:
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
}

func press(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		next, c := m.Update(key(k))
		m = next.(Model)
		if c != nil {
			cmd = c
		}
	}
	return m, cmd
}

func items() []Item {
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	return []Item{
		{File: "/s/a.yaml", Command: "exmd ~/work/one.md --state ~/runs/a.env", SavedAt: base.Add(-72 * time.Hour), WithOutput: 2, Cursor: 3},
		{File: "/s/b.yaml", Command: "exmd '~/my docs/two.md'", SavedAt: base.Add(-time.Hour), WithOutput: 0},
		{File: "/s/c.yaml", Command: "exmd three.md", SavedAt: base, Problem: "document no longer exists"},
	}
}

func view(t *testing.T, m Model) string {
	t.Helper()
	return ansi.Strip(m.View().Content)
}

func TestRowsShowCommandTimeAndProgress(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	sized, _ := New(items(), theme.Dark, nil).Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	m := sized.(Model)
	v := view(t, m)
	for _, want := range []string{
		"Saved sessions",
		"exmd ~/work/one.md --state ~/runs/a.env",
		"saved " + items()[0].SavedAt.Local().Format("2006-01-02 15:04"),
		"3 days ago", "2 block(s) with output", "cursor at block 3",
		"1 hour ago",
		"document no longer exists",
		"j/k move · enter open · q quit",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("the list is missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "d delete") {
		t.Error("a picker without a delete function advertises d")
	}
}

func TestMovementStaysInTheList(t *testing.T) {
	m := New(items(), theme.Dark, nil)
	m, _ = press(m, "k", "k")
	if m.cursor != 0 {
		t.Fatalf("cursor = %d, want 0", m.cursor)
	}
	m, _ = press(m, "j", "j", "j", "j")
	if m.cursor != 2 {
		t.Fatalf("cursor = %d, want 2", m.cursor)
	}
	if _, ok := m.Chosen(); ok {
		t.Fatal("moving around chose a session")
	}
	if m.Cancelled() {
		t.Fatal("moving around cancelled")
	}
}

func TestEnterChoosesTheHighlightedSession(t *testing.T) {
	m := New(items(), theme.Dark, nil)
	m, cmd := press(m, "j", "enter")
	if cmd == nil {
		t.Fatal("enter did not quit")
	}
	it, ok := m.Chosen()
	if !ok || it.File != "/s/b.yaml" {
		t.Fatalf("chosen = %+v, %v", it, ok)
	}
	if m.Cancelled() {
		t.Fatal("choosing reported a cancel")
	}
}

func TestEnterRefusesASessionThatCannotBeOpened(t *testing.T) {
	m := New(items(), theme.Dark, nil)
	m, cmd := press(m, "j", "j", "enter")
	if cmd != nil {
		t.Fatal("a refused session quit the picker")
	}
	if _, ok := m.Chosen(); ok {
		t.Fatal("a refused session was chosen")
	}
	if !strings.Contains(m.status, "document no longer exists") {
		t.Fatalf("status = %q, want the reason", m.status)
	}
}

func TestQuitCancels(t *testing.T) {
	for _, k := range []string{"q", "esc"} {
		m := New(items(), theme.Dark, nil)
		m, cmd := press(m, k)
		if cmd == nil || !m.Cancelled() {
			t.Fatalf("%s: cmd %v, cancelled %v", k, cmd, m.Cancelled())
		}
		if _, ok := m.Chosen(); ok {
			t.Fatalf("%s chose a session", k)
		}
	}
}

func TestDeleteRemovesTheRowAndKeepsTheCursorInRange(t *testing.T) {
	var deleted []string
	del := func(file string) error { deleted = append(deleted, file); return nil }
	m := New(items(), theme.Dark, del)
	m, _ = press(m, "j", "j")
	m, cmd := press(m, "d", "d")
	if cmd == nil {
		t.Fatal("d twice did not ask for a delete")
	}
	next, _ := m.Update(cmd())
	m = next.(Model)
	if len(deleted) != 1 || deleted[0] != "/s/c.yaml" {
		t.Fatalf("deleted = %v", deleted)
	}
	if len(m.items) != 2 || m.cursor != 1 {
		t.Fatalf("items = %d, cursor = %d", len(m.items), m.cursor)
	}
	if !strings.Contains(m.status, "session deleted") {
		t.Fatalf("status = %q", m.status)
	}
	if strings.Contains(view(t, m), "three.md") {
		t.Fatal("the deleted session is still listed")
	}
}

func TestDeleteFailureKeepsTheRow(t *testing.T) {
	del := func(string) error { return errors.New("read-only file system") }
	m := New(items(), theme.Dark, del)
	m, cmd := press(m, "d", "d")
	next, _ := m.Update(cmd())
	m = next.(Model)
	if len(m.items) != 3 {
		t.Fatalf("items = %d, want 3", len(m.items))
	}
	if !strings.Contains(m.status, "read-only file system") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestEmptyListQuitsOnEnter(t *testing.T) {
	m := New(nil, theme.Dark, nil)
	if !strings.Contains(view(t, m), "no saved sessions") {
		t.Fatalf("view:\n%s", view(t, m))
	}
	m, cmd := press(m, "enter")
	if cmd == nil || !m.Cancelled() {
		t.Fatalf("cmd %v, cancelled %v", cmd, m.Cancelled())
	}
}

func TestLongListScrollsToTheCursor(t *testing.T) {
	var many []Item
	for i := 0; i < 40; i++ {
		many = append(many, Item{File: "/s/x.yaml", Command: "exmd doc" + string(rune('a'+i%26)) + ".md", SavedAt: time.Now()})
	}
	m := New(many, theme.Dark, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 20})
	m, _ = press(sized.(Model), "G")
	v := view(t, m)
	if !strings.Contains(v, "40 of 40") {
		t.Fatalf("the counter is missing:\n%s", v)
	}
	if strings.Contains(v, "exmd doca.md") {
		t.Fatal("the first row is still shown at the end of a long list")
	}
}

func TestRowsAreCutToTheWidth(t *testing.T) {
	m := New(items(), theme.Dark, nil)
	sized, _ := m.Update(tea.WindowSizeMsg{Width: 30, Height: 24})
	m = sized.(Model)
	for _, line := range strings.Split(view(t, m), "\n") {
		if w := ansi.StringWidth(line); w > 30 {
			t.Fatalf("a row is %d cells wide: %q", w, line)
		}
	}
}

func TestAgeWording(t *testing.T) {
	now = func() time.Time { return time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	base := now()
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{base.Add(-10 * time.Second), "just now"},
		{base.Add(-time.Minute), "1 minute ago"},
		{base.Add(-5 * time.Minute), "5 minutes ago"},
		{base.Add(-time.Hour), "1 hour ago"},
		{base.Add(-3 * time.Hour), "3 hours ago"},
		{base.Add(-25 * time.Hour), "1 day ago"},
		{base.Add(-72 * time.Hour), "3 days ago"},
	} {
		if got := age(tc.at); got != tc.want {
			t.Errorf("age(%v) = %q, want %q", tc.at, got, tc.want)
		}
	}
}

// --- review fixes ---

func manyItems(n int) []Item {
	var out []Item
	for i := 0; i < n; i++ {
		out = append(out, Item{
			File:    fmt.Sprintf("/s/%02d.yaml", i),
			Command: fmt.Sprintf("exmd doc%02d.md", i),
			SavedAt: time.Now(),
		})
	}
	return out
}

func sized(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

// firstShown is the number of the first document row on screen.
func firstShown(t *testing.T, m Model, n int) int {
	t.Helper()
	v := view(t, m)
	for i := 0; i < n; i++ {
		if strings.Contains(v, fmt.Sprintf("doc%02d.md", i)) {
			return i
		}
	}
	t.Fatalf("no row on screen:\n%s", v)
	return -1
}

// An unreadable snapshot has no saved time: no date, no age, only the reason.
func TestUnreadableRowShowsNoDate(t *testing.T) {
	m := New([]Item{{File: "/s/bad.yaml", Command: "~/.config/exmd/sessions/bad.yaml", Problem: "yaml: line 2: boom"}}, theme.Dark, nil)
	v := view(t, m)
	for _, bad := range []string{"saved", "0001", "days ago", "block(s)"} {
		if strings.Contains(v, bad) {
			t.Errorf("an unreadable row shows %q:\n%s", bad, v)
		}
	}
	if !strings.Contains(v, "yaml: line 2: boom") {
		t.Fatalf("the reason is missing:\n%s", v)
	}
}

// Moving the cursor inside the window moves only the highlight: the rows stay
// where they are until the cursor leaves the window.
func TestScrollWindowStaysPutWhileTheCursorMovesInside(t *testing.T) {
	m := sized(t, New(manyItems(12), theme.Dark, nil), 80, 14) // 3 rows fit
	m, _ = press(m, "G")
	if got := firstShown(t, m, 12); got != 9 {
		t.Fatalf("at the end the first row is %d, want 9", got)
	}
	m, _ = press(m, "k")
	if got := firstShown(t, m, 12); got != 9 {
		t.Fatalf("one up: the window moved to %d, want it to stay at 9", got)
	}
	m, _ = press(m, "k")
	if got := firstShown(t, m, 12); got != 9 {
		t.Fatalf("two up: the window moved to %d, want it to stay at 9", got)
	}
	m, _ = press(m, "k")
	if got := firstShown(t, m, 12); got != 8 {
		t.Fatalf("above the window: first row is %d, want 8", got)
	}
}

func TestScrollFollowsTheCursorDown(t *testing.T) {
	m := sized(t, New(manyItems(12), theme.Dark, nil), 80, 14)
	m, _ = press(m, "j", "j")
	if got := firstShown(t, m, 12); got != 0 {
		t.Fatalf("the window moved early: %d", got)
	}
	m, _ = press(m, "j")
	if got := firstShown(t, m, 12); got != 1 {
		t.Fatalf("past the window: first row is %d, want 1", got)
	}
}

// A resize must not leave the cursor outside the window.
func TestResizeKeepsTheCursorVisible(t *testing.T) {
	m := sized(t, New(manyItems(12), theme.Dark, nil), 80, 30)
	m, _ = press(m, "G")
	m = sized(t, m, 80, 14)
	if !strings.Contains(view(t, m), "doc11.md") {
		t.Fatalf("the cursor row is off screen after a resize:\n%s", view(t, m))
	}
}

func TestOneDDeletesNothing(t *testing.T) {
	deleted := 0
	m := New(items(), theme.Dark, func(string) error { deleted++; return nil })
	m, cmd := press(m, "d")
	if cmd != nil {
		t.Fatal("a single d asked for a delete")
	}
	if deleted != 0 {
		t.Fatal("a single d deleted a session")
	}
	if !strings.Contains(m.status, "press d again to delete") || !strings.Contains(m.status, "one.md") {
		t.Fatalf("status = %q, want the warning naming the session", m.status)
	}
	if !strings.Contains(view(t, m), "press d again to delete") {
		t.Fatal("the warning is not on screen")
	}
}

func TestTwoDsOnTheSameRowDeleteOnce(t *testing.T) {
	deleted := 0
	m := New(items(), theme.Dark, func(string) error { deleted++; return nil })
	_, cmd := press(m, "d", "d")
	if cmd == nil {
		t.Fatal("d twice did not ask for a delete")
	}
	cmd()
	if deleted != 1 {
		t.Fatalf("deleted %d times, want 1", deleted)
	}
}

// Any other key withdraws the pending delete, and a pending delete does not
// carry over to another row.
func TestAnotherKeyWithdrawsThePendingDelete(t *testing.T) {
	for _, keys := range [][]string{
		{"d", "j", "d"},
		{"d", "k", "d"},
		{"d", "x", "d"},
		{"d", "g", "d"},
	} {
		deleted := 0
		m := New(items(), theme.Dark, func(string) error { deleted++; return nil })
		m, _ = press(m, "j") // so k has somewhere to go
		_, cmd := press(m, keys...)
		if cmd != nil {
			t.Errorf("%v asked for a delete", keys)
		}
		if deleted != 0 {
			t.Errorf("%v deleted a session", keys)
		}
	}

	// And quitting after the first d leaves everything alone.
	deleted := 0
	m := New(items(), theme.Dark, func(string) error { deleted++; return nil })
	_, cmd := press(m, "d", "q")
	if cmd == nil {
		t.Fatal("q did not quit")
	}
	if deleted != 0 {
		t.Fatal("quitting after d deleted a session")
	}
}

// The path that identifies a session is never drawn and never cleaned: a
// row whose command carries an escape sequence is drawn safely and still
// deletes the real file.
func TestRowIsDrawnSafelyAndDeletesTheRealFile(t *testing.T) {
	real := "/s/we\x1b[2Jird.yaml"
	var got string
	m := New([]Item{{File: real, Command: "exmd we\x1b[2Jird.md", SavedAt: time.Now()}}, theme.Dark,
		func(f string) error { got = f; return nil })
	if strings.Contains(m.View().Content, "\x1b[2J") {
		t.Fatal("an escape sequence from a path reached the screen")
	}
	_, cmd := press(m, "d", "d")
	cmd()
	if got != real {
		t.Fatalf("deleted %q, want the real path %q", got, real)
	}
}
