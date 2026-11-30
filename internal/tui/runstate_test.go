package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/exec"
)

// railFor returns the rail cells drawn beside a block's rows.
func railFor(m Model, index int) []string {
	rows := strings.Split(m.railView(), "\n")
	bm := m.out.Blocks[index]
	start := m.displayLine(bm.Line+1) - m.content.YOffset() + 1
	end := m.displayLine(bm.End) - m.content.YOffset() + 1
	var out []string
	for r := start; r < end; r++ {
		if r >= 0 && r < len(rows) {
			out = append(out, rows[r])
		}
	}
	return out
}

// allCells reports whether every cell equals want.
func allCells(cells []string, want string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		if c != want {
			return false
		}
	}
	return true
}

// labelOf returns the plain text of a block's label line.
func labelOf(m Model, index int) string {
	lines := m.rawContentLines()
	return ansi.Strip(lines[m.displayLine(m.out.Blocks[index].Line)])
}

// TestCursorBarIsBlueInEveryState: the block holding the cursor is drawn
// with the blue cursor bar whether it is idle, finished or failed, while
// other executed blocks keep their state colors.
func TestCursorBarIsBlueInEveryState(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	m := newViewerFromDoc(t, 120, 40, "../../internal/exec/testdata/fail.md", nil)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	m = pressKey(m, runeKey('g'))
	m = pressKey(m, runeKey('`'))
	cursor := m.styles.cursorBar.Render("▌")

	if !allCells(railFor(m, 0), cursor) {
		t.Fatalf("idle selected block: rail %q, want the cursor bar", railFor(m, 0))
	}

	m = runSelectedBlock(t, m) // block 1 succeeds
	if !allCells(railFor(m, 0), cursor) {
		t.Fatal("finished selected block should keep the blue cursor bar")
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = runSelectedBlock(t, m) // block 2 fails
	if m.inline[1].status == 0 {
		t.Fatal("test setup: block 2 should fail")
	}
	if !allCells(railFor(m, 1), cursor) {
		t.Fatal("failed selected block should show the blue cursor bar")
	}
	if !allCells(railFor(m, 0), m.styles.railDone.Render("▌")) {
		t.Fatal("the finished block without the cursor should keep its green bar")
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	if !allCells(railFor(m, 1), m.styles.railFail.Render("▌")) {
		t.Fatal("the failed block without the cursor should keep its red bar")
	}
	if !allCells(railFor(m, 0), cursor) {
		t.Fatal("the cursor bar did not follow the selection")
	}

	// Outside block selection the bar beside the heading is unchanged.
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if strings.Contains(m.railView(), cursor) {
		t.Fatal("the cursor bar stayed after leaving block selection")
	}
}

// TestStatusMarkers: an executed block's label ends with its state, so the
// state stays visible on the block that holds the blue cursor.
func TestStatusMarkers(t *testing.T) {
	m := enterBlockModeFromFirstHeading(t, newViewer(t, 120, 40))
	st := m.stateFor(0)
	base := strings.TrimRight(labelOf(m, 0), " ")

	for _, tc := range []struct {
		name string
		set  func()
		want string
	}{
		{"running", func() { st.active, st.done = true, false }, "  " + spinnerFrame(m.spin) + " running"},
		{"done", func() { st.active, st.done, st.status = false, true, 0 }, "  ✓"},
		{"failed", func() { st.status = 3 }, "  ✗ exit 3"},
		{"stopped", func() { st.status, st.result = -1, &exec.RunResult{Interrupted: true} }, "  ✗ stopped"},
	} {
		tc.set()
		m.rebuildInlineBox(0)
		m.setContent()
		if got := labelOf(m, 0); got != base+tc.want {
			t.Errorf("%s: label = %q, want %q", tc.name, got, base+tc.want)
		}
	}
}

// TestRerunClearsOutputFirst: pressing enter on a block that already ran
// removes its output at once and shows the running row; the new output only
// appears once the clear hold is over, even if it is identical, and the
// footer says the output was replaced.
func TestRerunClearsOutputFirst(t *testing.T) {
	m := runSelectedBlock(t, enterBlockModeFromFirstHeading(t, newViewer(t, 120, 40)))
	first := strings.Join(m.inline[0].lines, "\n")
	if !strings.Contains(first, "author:") {
		t.Fatalf("test setup: unexpected output %q", first)
	}

	defer func(d time.Duration) { clearHold = d }(clearHold)
	clearHold = time.Hour

	mm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mm.(Model)
	box := ansi.Strip(strings.Join(m.inline[0].box, "\n"))
	if strings.Contains(box, "author:") {
		t.Fatalf("old output still shown after enter:\n%s", box)
	}
	if !strings.Contains(box, "running…") {
		t.Fatalf("no running row after enter:\n%s", box)
	}

	m = pump(t, m, cmd)
	st := m.inline[0]
	if !st.done || strings.Join(st.lines, "\n") != first {
		t.Fatalf("rerun did not finish with the same output: %q", st.lines)
	}
	if box := ansi.Strip(strings.Join(st.box, "\n")); strings.Contains(box, "author:") || !strings.Contains(box, "running…") {
		t.Fatalf("output revealed during the clear hold:\n%s", box)
	}
	if !strings.Contains(labelOf(m, 0), " running") {
		t.Fatal("label should still show running during the clear hold")
	}

	// The hold ends: the next tick reveals the output and stops ticking.
	st.revealAt = time.Now().Add(-time.Millisecond)
	if next := m.advanceSpinner(); next != nil {
		t.Fatal("spinner kept ticking after the hold ended")
	}
	box = ansi.Strip(strings.Join(st.box, "\n"))
	if !strings.Contains(box, "author:") || strings.Contains(box, "running…") {
		t.Fatalf("output not revealed after the hold:\n%s", box)
	}
	if !strings.Contains(labelOf(m, 0), "✓") {
		t.Fatalf("label after the hold = %q, want ✓", labelOf(m, 0))
	}
	if !strings.Contains(m.flash, "block 1 rerun — output replaced") {
		t.Fatalf("footer = %q, want the rerun notice", m.flash)
	}
}

// TestFirstRunHasNoRerunNotice: only a run that replaced earlier output says
// so in the footer.
func TestFirstRunHasNoRerunNotice(t *testing.T) {
	m := runSelectedBlock(t, enterBlockModeFromFirstHeading(t, newViewer(t, 120, 40)))
	if strings.Contains(m.flash, "rerun") {
		t.Fatalf("first run footer = %q", m.flash)
	}
}

// TestSpinnerOnlyTicksWhileRunning: the spinner animates while a block runs
// and schedules nothing once every block is idle.
func TestSpinnerOnlyTicksWhileRunning(t *testing.T) {
	m := enterBlockModeFromFirstHeading(t, newViewer(t, 120, 40))
	st := m.stateFor(0)
	st.active = true
	m.rebuildInlineBox(0)

	before := labelOf(m, 0)
	if cmd := m.advanceSpinner(); cmd == nil {
		t.Fatal("spinner stopped while a block runs")
	}
	if after := labelOf(m, 0); after == before {
		t.Fatalf("spinner frame did not advance: %q", after)
	}

	st.active, st.done = false, true
	if cmd := m.advanceSpinner(); cmd != nil {
		t.Fatal("spinner kept ticking with nothing running")
	}
	if m.spinning {
		t.Fatal("spinner still marked as running")
	}
	if strings.Contains(strings.Join(st.box, "\n"), "running…") {
		t.Fatal("running row left in the box after the run")
	}
}

// TestMarkerKeepsShortLabelsWhole: the marker follows the label instead of
// cutting it short.
func TestMarkerKeepsShortLabelsWhole(t *testing.T) {
	m := enterBlockModeFromFirstHeading(t, newViewer(t, 120, 40))
	label := strings.TrimRight(labelOf(m, 0), " ")
	st := m.stateFor(0)
	st.done, st.stale, st.lines = true, true, []string{"x"}
	m.rebuildInlineBox(0)
	m.setContent()
	if got := labelOf(m, 0); got != label+"  ✓  · stale" {
		t.Fatalf("label = %q, want %q", got, label+"  ✓  · stale")
	}
}
