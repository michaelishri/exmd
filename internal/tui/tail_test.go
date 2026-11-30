package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// tailViewer opens a runbook whose first block prints ten lines with tail=3
// and whose second prints ten lines with no limit, with the first selected.
func tailViewer(t *testing.T) Model {
	t.Helper()
	path := filepath.Join(t.TempDir(), "doc.md")
	src := "---\ntype: runbook\n---\n# Tail\n\n" +
		"```bash exec tail=3\nfor i in $(seq 1 10); do echo \"line $i\"; done\n```\n\n" +
		"```bash exec\nfor i in $(seq 1 10); do echo \"row $i\"; done\n```\n"
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, path, nil)
	m = pressKey(m, runeKey('`'))
	if m.blockSel != 0 {
		t.Fatalf("test setup: blockSel = %d", m.blockSel)
	}
	return m
}

func boxText(m Model, index int) string {
	return ansi.Strip(strings.Join(m.inline[index].box, "\n"))
}

// TestTailShowsLastLines: a tail=3 block shows its last three lines under a
// row counting the hidden ones, and the footer offers o.
func TestTailShowsLastLines(t *testing.T) {
	m := runSelectedBlock(t, tailViewer(t))
	box := boxText(m, 0)
	for i := 1; i <= 7; i++ {
		if strings.Contains(box, fmt.Sprintf("line %d ", i)) {
			t.Fatalf("hidden line %d shown:\n%s", i, box)
		}
	}
	for i := 8; i <= 10; i++ {
		if !strings.Contains(box, fmt.Sprintf("line %d", i)) {
			t.Fatalf("line %d missing:\n%s", i, box)
		}
	}
	if !strings.Contains(box, "… 7 earlier line(s) — o to show all") {
		t.Fatalf("no hidden-lines row:\n%s", box)
	}
	if hints := m.keyHints(); !strings.Contains(hints, "o show all (7 hidden)") {
		t.Fatalf("footer hints = %q", hints)
	}
}

// TestTailToggle: o shows every line, o again collapses, and a rerun starts
// collapsed.
func TestTailToggle(t *testing.T) {
	m := runSelectedBlock(t, tailViewer(t))
	m = pressKey(m, runeKey('o'))
	box := boxText(m, 0)
	for i := 1; i <= 10; i++ {
		if !strings.Contains(box, fmt.Sprintf("line %d", i)) {
			t.Fatalf("expanded box misses line %d:\n%s", i, box)
		}
	}
	if strings.Contains(box, "earlier line") {
		t.Fatalf("expanded box still has the hidden row:\n%s", box)
	}
	if hints := m.keyHints(); !strings.Contains(hints, "o collapse") {
		t.Fatalf("footer hints = %q", hints)
	}

	m = pressKey(m, runeKey('o'))
	if !strings.Contains(boxText(m, 0), "… 7 earlier line(s)") {
		t.Fatal("o did not collapse the output again")
	}

	m = pressKey(m, runeKey('o'))
	m = runSelectedBlock(t, m)
	if !strings.Contains(boxText(m, 0), "… 7 earlier line(s)") {
		t.Fatal("a rerun should start collapsed")
	}
}

// TestTailCopiesEverything: c copies the full output, not just the tail.
func TestTailCopiesEverything(t *testing.T) {
	m := runSelectedBlock(t, tailViewer(t))
	seq := captureClipboard(t, func() { m = pressCopy(m) })
	got := clipPayload(t, seq)
	var want string
	for i := 1; i <= 10; i++ {
		want += fmt.Sprintf("line %d\n", i)
	}
	if got != strings.TrimRight(want, "\n") {
		t.Fatalf("copied %q, want all ten lines", got)
	}
}

// TestNoTailShowsEverything: a block without tail=N is unaffected, and o
// explains how to limit it.
func TestNoTailShowsEverything(t *testing.T) {
	m := tailViewer(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = runSelectedBlock(t, m)
	box := boxText(m, 1)
	for i := 1; i <= 10; i++ {
		if !strings.Contains(box, fmt.Sprintf("row %d", i)) {
			t.Fatalf("untailed block misses row %d:\n%s", i, box)
		}
	}
	if strings.Contains(m.keyHints(), "o ") {
		t.Fatalf("footer offers o for an untailed block: %q", m.keyHints())
	}
	m = pressKey(m, runeKey('o'))
	if !strings.Contains(m.flash, "add tail=N") {
		t.Fatalf("flash = %q", m.flash)
	}
}

// TestTailWithFewLines: when a block prints no more than its limit there is
// nothing to hide and o says so.
func TestTailWithFewLines(t *testing.T) {
	m := tailViewer(t)
	st := m.stateFor(0)
	st.done, st.lines = true, []string{"a", "b"}
	m.rebuildInlineBox(0)
	if strings.Contains(boxText(m, 0), "earlier line") {
		t.Fatal("hidden row shown with nothing hidden")
	}
	m = pressKey(m, runeKey('o'))
	if !strings.Contains(m.flash, "nothing hidden") {
		t.Fatalf("flash = %q", m.flash)
	}
}

// TestTailLiveWhileRunning: while a block runs, only its latest lines show.
func TestTailLiveWhileRunning(t *testing.T) {
	m := tailViewer(t)
	st := m.stateFor(0)
	st.active = true
	for i := 1; i <= 5; i++ {
		st.write([]byte(fmt.Sprintf("line %d\n", i)))
	}
	m.rebuildInlineBox(0)
	box := boxText(m, 0)
	if strings.Contains(box, "line 2 ") || !strings.Contains(box, "line 5") || !strings.Contains(box, "… 2 earlier line(s)") {
		t.Fatalf("live box:\n%s", box)
	}
}
