package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/michaelishri/exmd/internal/theme"
)

// bgOf reports whether a rendered row paints cells on the given surface.
func bgOf(line string, c theme.Color) bool {
	return strings.Contains(line, trueColorSeq(c, true))
}

// selectFirstBlock opens block selection on the first block of fail.md.
func selectFirstBlock(t *testing.T) Model {
	t.Helper()
	m := newViewerFromDoc(t, 120, 40, "../../internal/exec/testdata/fail.md", nil)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	m = pressKey(m, runeKey('g'))
	return pressKey(m, runeKey('`'))
}

// codeRows are the rows of a block's code surface in the content lines: the
// rows below its label up to where its output box would start.
func codeRows(m Model, index int) []string {
	bm := m.out.Blocks[index]
	lines := m.rawContentLines()
	return lines[m.displayLine(bm.Line+1):m.displayLine(bm.End)]
}

// TestSelectedBlockCodeUsesSelectedSurface: only the selected block's code
// rows are on the selected shade; every other block keeps the normal one.
func TestSelectedBlockCodeUsesSelectedSurface(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	m := selectFirstBlock(t)
	th := m.theme

	for i := range m.out.Blocks {
		rows := codeRows(m, i)
		if len(rows) == 0 {
			t.Fatalf("block %d has no code rows", i)
		}
		for _, row := range rows {
			selected, normal := bgOf(row, th.ExecSelected()), bgOf(row, th.ExecPanel)
			if i == m.blockSel && (!selected || normal) {
				t.Fatalf("selected block row not on the selected shade: %q", row)
			}
			if i != m.blockSel && (selected || !normal) {
				t.Fatalf("block %d row should keep the normal shade: %q", i, row)
			}
		}
	}

	// The shade follows the cursor.
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	for _, row := range codeRows(m, 1) {
		if !bgOf(row, th.ExecSelected()) {
			t.Fatalf("shade did not follow the cursor: %q", row)
		}
	}
	for _, row := range codeRows(m, 0) {
		if bgOf(row, th.ExecSelected()) {
			t.Fatalf("shade stayed on the old block: %q", row)
		}
	}

	// Leaving block selection removes it.
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if strings.Contains(strings.Join(m.rawContentLines(), "\n"), trueColorSeq(th.ExecSelected(), true)) {
		t.Fatal("selected shade stayed after leaving block selection")
	}
}

// boxRows returns a block's output box rows in the content lines.
func boxRows(m Model, index int) []string {
	start := m.displayLine(m.out.Blocks[index].End-1) + 1
	return m.rawContentLines()[start : start+len(m.inline[index].box)]
}

// TestOutputBoxFollowsSelection: the selected block's output box is on the
// selected shade, every other block's box keeps the normal one, and the
// shade moves with the cursor — also for output cut short by tail=N.
func TestOutputBoxFollowsSelection(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	m := selectFirstBlock(t)
	m = runSelectedBlock(t, m)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = runSelectedBlock(t, m)
	th := m.theme

	check := func(selected int) {
		t.Helper()
		for i := 0; i < 2; i++ {
			rows := boxRows(m, i)
			if len(rows) == 0 {
				t.Fatalf("setup: block %d has no output box", i)
			}
			for _, row := range rows {
				if row == "" {
					continue // a spacer row carries no shade
				}
				onSel, onNormal := bgOf(row, th.ExecSelected()), bgOf(row, th.ExecPanel)
				if i == selected && (!onSel || onNormal) {
					t.Fatalf("selected block's output row is not on the selected shade: %q", row)
				}
				if i != selected && (onSel || !onNormal) {
					t.Fatalf("block %d's output row should keep the normal shade: %q", i, row)
				}
			}
		}
	}
	check(1)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	check(0)

	// The cached box itself is never modified by the swap.
	for _, row := range m.inline[1].box {
		if bgOf(row, th.ExecSelected()) {
			t.Fatal("the cached output box was tinted in place")
		}
	}
}

// TestTailedOutputIsTinted: a box cut short by tail=N is tinted too,
// including its "earlier lines" row.
func TestTailedOutputIsTinted(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	p := filepath.Join(t.TempDir(), "tail.md")
	src := "---\ntype: runbook\n---\n\n```bash exec tail=2\nseq 1 10\n```\n"
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, p, nil)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab})
	m = pressKey(m, runeKey('`'))
	m = runSelectedBlock(t, m)
	rows := boxRows(m, 0)
	if !strings.Contains(strings.Join(rows, "\n"), "earlier") {
		t.Fatal("setup: the tail row is missing")
	}
	for _, row := range rows {
		if row != "" && !bgOf(row, m.theme.ExecSelected()) {
			t.Fatalf("row not on the selected shade: %q", row)
		}
	}
}

// TestRailShowsStateNotSelection: the rail is idle for a selected block that
// has not run, and shows the run state once it has.
func TestRailShowsStateNotSelection(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	m := selectFirstBlock(t)
	if strings.Contains(m.railView(), "▌") && !strings.Contains(m.railView(), m.styles.gutterBar.Render("▌")) {
		t.Fatalf("an unrun selected block should have no state bar:\n%s", m.railView())
	}
	m = runSelectedBlock(t, m)
	if !allCells(railFor(m, 0), m.styles.railDone.Render("▌")) {
		t.Fatal("finished block should show the green bar")
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = runSelectedBlock(t, m)
	if !allCells(railFor(m, 1), m.styles.railFail.Render("▌")) {
		t.Fatal("failed block should show the red bar")
	}
}

// TestNoColorMarksSelectedBlockWithBar: without color there is no shade to
// change, so a plain bar marks the selected block.
func TestNoColorMarksSelectedBlockWithBar(t *testing.T) {
	defer useProfile(colorprofile.Ascii)()
	m := selectFirstBlock(t)
	if !allCells(railFor(m, 0), "▌") {
		t.Fatalf("selected block should carry a plain bar, got %q", railFor(m, 0))
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if len(railFor(m, 0)) > 0 && allCells(railFor(m, 0), "▌") {
		t.Fatal("the bar stayed on the old block")
	}
}

// TestSelectedShadeInEveryTheme: the shade works in every theme and follows a
// live theme switch.
func TestSelectedShadeInEveryTheme(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	for _, name := range theme.Names() {
		th, err := theme.Resolve(name, true)
		if err != nil || th.Name == theme.Notty.Name {
			continue
		}
		t.Run(name, func(t *testing.T) {
			m := selectFirstBlock(t)
			m.theme, m.styles = th, newStyles(th)
			m.relayout()
			for _, row := range codeRows(m, 0) {
				if !bgOf(row, th.ExecSelected()) {
					t.Fatalf("row not on the selected shade of %s: %q", name, row)
				}
			}
		})
	}
}

// TestSelectedSeparatorIsVisible: under the selected block the line between
// code and output keeps 3:1 against the selected shade in every theme, and is
// drawn in that stronger tone only for the selected block.
func TestSelectedSeparatorIsVisible(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	for _, name := range theme.Names() {
		th, err := theme.Resolve(name, true)
		if err != nil || th.Name == theme.Notty.Name {
			continue
		}
		fg := theme.AdjustForSurface(th.Separator, th.ExecSelected(), edgeContrast)
		if c := theme.Contrast(fg, th.ExecSelected()); c < edgeContrast {
			t.Errorf("%s: separator %s has contrast %.2f on the selected shade, want ≥ %.1f", name, fg, c, edgeContrast)
		}
	}

	m := selectFirstBlock(t)
	m = runSelectedBlock(t, m)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = runSelectedBlock(t, m)
	th := m.theme
	strong := trueColorSeq(theme.AdjustForSurface(th.Separator, th.ExecSelected(), edgeContrast), false)
	for i, wantStrong := range []bool{false, true} {
		edge := boxRows(m, i)[0]
		if got := strings.Contains(edge, strong); got != wantStrong {
			t.Fatalf("block %d separator strong tone = %v, want %v: %q", i, got, wantStrong, edge)
		}
		if wantStrong && !bgOf(edge, th.ExecSelected()) {
			t.Fatalf("selected separator is not on the selected shade: %q", edge)
		}
	}
}
