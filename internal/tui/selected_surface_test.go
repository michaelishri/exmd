package tui

import (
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

// TestOutputBoxKeepsNormalSurface: the selected block's output box is not
// tinted, whether the output is complete or cut short by tail=N.
func TestOutputBoxKeepsNormalSurface(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	m := selectFirstBlock(t)
	m = runSelectedBlock(t, m)
	th := m.theme
	box := m.inline[0].box
	if len(box) == 0 {
		t.Fatal("setup: no output box")
	}
	lines := m.rawContentLines()
	start := m.displayLine(m.out.Blocks[0].End)
	for _, row := range lines[start : start+len(box)] {
		if bgOf(row, th.ExecSelected()) {
			t.Fatalf("output row is on the selected shade: %q", row)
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
