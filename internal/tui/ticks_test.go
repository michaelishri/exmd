package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/progress"
	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/theme"
)

// colorSGR matches a sequence that sets a foreground or background color;
// bold alone is expected in the notty theme.
var colorSGR = regexp.MustCompile(`\x1b\[[0-9;]*(3[0-7]|4[0-7]|9[0-7]|10[0-7]|38|48)[0-9;]*m`)

const ticksSource = "# Title\n\n## One\n\ntext\n\n## Two\n\nmore\n\n## Three\n\nend\n"

func ticksDoc(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runbook.md")
	if err := os.WriteFile(path, []byte(ticksSource), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func ticksViewer(t *testing.T, path string) Model {
	t.Helper()
	return newViewerFromDoc(t, 120, 40, path, nil)
}

func space(m Model) Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	return next.(Model)
}

func shiftX(m Model) Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: 'X', Text: "X", Mod: tea.ModShift})
	return next.(Model)
}

// onHeading puts the sidebar cursor on a heading, the way moving there does.
func onHeading(m Model, i int) Model {
	m.outline.sel = i
	return m
}

// TestSpaceTicksTheHighlightedHeading: the key works from the document, on
// the entry the sidebar cursor is on, and the tick is drawn in its column.
func TestSpaceTicksTheHighlightedHeading(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := ticksViewer(t, ticksDoc(t))
	m = onHeading(m, 0)
	m = space(m)
	if !strings.Contains(m.flash, "ticked") || !strings.Contains(m.flash, "One") {
		t.Fatalf("flash = %q", m.flash)
	}
	if !m.outline.entries[0].ticked {
		t.Fatal("the entry is not ticked")
	}
	if !strings.Contains(m.View().Content, "✓") {
		t.Fatal("no tick on screen")
	}
	// And it is saved for the document.
	saved, err := progress.Load(m.doc.Path)
	if err != nil || saved.Len() != 1 {
		t.Fatalf("saved = %v, %v", saved, err)
	}
	// A second press takes it off again.
	m = space(m)
	if m.outline.entries[0].ticked {
		t.Fatal("the tick stayed after a second press")
	}
	if saved, _ := progress.Load(m.doc.Path); saved.Len() != 0 {
		t.Fatalf("saved = %v", saved)
	}
}

// TestTickKeepsTheLabelColumn: a tick sits in the last two columns, so
// ticking a row moves nothing and changes no row's width.
func TestTickKeepsTheLabelColumn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	plain := onHeading(ticksViewer(t, ticksDoc(t)), 1) // cursor on "Two"
	ticked := plain
	ticked.outline.entries = append([]outlineEntry(nil), plain.outline.entries...)
	ticked.outline.entries[0].ticked = true // "One" ticked, cursor unchanged

	before := strings.Split(ansi.Strip(plain.outlineView()), "\n")
	after := strings.Split(ansi.Strip(ticked.outlineView()), "\n")
	if len(before) != len(after) {
		t.Fatalf("rows changed: %d → %d", len(before), len(after))
	}
	sawTick := false
	for i := range before {
		if ansi.StringWidth(before[i]) != ansi.StringWidth(after[i]) {
			t.Errorf("row %d changed width:\n%q\n%q", i, before[i], after[i])
		}
		if strings.Replace(after[i], "✓", " ", 1) != before[i] {
			t.Errorf("row %d differs beyond the tick:\n%q\n%q", i, before[i], after[i])
		}
		if strings.Contains(after[i], "✓") {
			sawTick = true
		}
	}
	if !sawTick {
		t.Fatal("the tick is not drawn in the sidebar")
	}
}

func TestNothingToTickOnTheTitleRowAndBlocksTab(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := ticksViewer(t, ticksDoc(t))
	m.outline.sel = -1
	m = space(m) // the title row
	if !strings.Contains(m.flash, "nothing to tick") {
		t.Fatalf("title row: flash = %q", m.flash)
	}
	if m.ticks.Len() != 0 {
		t.Fatal("the title row was ticked")
	}
	m = pressKey(m, runeKey('t')) // blocks tab
	m = space(onHeading(m, 0))
	if !strings.Contains(m.flash, "ticks are for headings") {
		t.Fatalf("blocks tab: flash = %q", m.flash)
	}
	if m.ticks.Len() != 0 {
		t.Fatal("a block was ticked")
	}
}

// Ticks follow their heading across edits, and a rename loses one.
func TestTicksSurviveAReloadAndFollowEdits(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := ticksDoc(t)
	m := ticksViewer(t, path)
	m = space(onHeading(m, 0))
	key := m.outline.entries[0].key

	// A new section above it, then r.
	if err := os.WriteFile(path, []byte("# Title\n\n## Zero\n\nnew\n\n"+strings.SplitN(ticksSource, "\n\n", 2)[1]), 0o600); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey('r'))
	var ticked []string
	for _, e := range m.outline.entries {
		if e.ticked {
			ticked = append(ticked, e.key)
		}
	}
	if len(ticked) != 1 || ticked[0] != key {
		t.Fatalf("ticked = %v, want %q", ticked, key)
	}
	if !m.outline.entries[1].ticked {
		t.Fatal("the tick did not follow the heading down")
	}

	// Renaming the heading loses its tick.
	if err := os.WriteFile(path, []byte(strings.Replace(ticksSource, "## One", "## Uno", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey('r'))
	for _, e := range m.outline.entries {
		if e.ticked {
			t.Fatalf("a renamed heading kept its tick: %q", e.label)
		}
	}
}

func TestClearAllNeedsTwoPresses(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := ticksDoc(t)
	m := ticksViewer(t, path)
	m = space(onHeading(m, 0))
	m = space(onHeading(m, 1))
	if m.ticks.Len() != 2 {
		t.Fatalf("ticks = %d, want 2", m.ticks.Len())
	}

	m = shiftX(m)
	if !strings.Contains(m.flash, "press X again to clear 2") {
		t.Fatalf("flash = %q", m.flash)
	}
	if m.ticks.Len() != 2 {
		t.Fatal("the first X cleared ticks")
	}
	m = shiftX(m)
	if m.ticks.Len() != 0 || !strings.Contains(m.flash, "ticks cleared") {
		t.Fatalf("ticks = %d, flash = %q", m.ticks.Len(), m.flash)
	}
	if saved, _ := progress.Load(path); saved.Len() != 0 {
		t.Fatalf("saved = %v", saved)
	}
	for _, e := range m.outline.entries {
		if e.ticked {
			t.Fatal("a row still shows a tick")
		}
	}
}

func TestAnotherKeyWithdrawsTheClear(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := ticksViewer(t, ticksDoc(t))
	m = space(onHeading(m, 0))
	m = shiftX(m)
	m = pressKey(m, runeKey('j'))
	m = shiftX(m)
	if m.ticks.Len() != 1 {
		t.Fatalf("ticks = %d, want 1", m.ticks.Len())
	}
	if !strings.Contains(m.flash, "press X again") {
		t.Fatalf("flash = %q", m.flash)
	}
}

func TestClearWithNoTicksSaysSo(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := shiftX(ticksViewer(t, ticksDoc(t)))
	if !strings.Contains(m.flash, "no ticks to clear") {
		t.Fatalf("flash = %q", m.flash)
	}
}

// Ticks are kept even when session saving is off.
func TestTicksAreSavedWithSessionSavingOff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := ticksDoc(t)
	space(onHeading(ticksViewer(t, path).WithoutSessionSaving(), 0))
	if saved, _ := progress.Load(path); saved.Len() != 1 {
		t.Fatalf("saved = %v", saved)
	}
	if s, _ := session.Load(path, ""); s != nil {
		t.Fatal("a session was written")
	}
}

func TestUnreadableTicksFileIsReportedAndReplaced(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := ticksDoc(t)
	file, err := progress.Path(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("version: 99\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := ticksViewer(t, path)
	if !strings.Contains(m.flash, "cannot read ticks") {
		t.Fatalf("flash = %q", m.flash)
	}
	if m.ticks.Len() != 0 {
		t.Fatal("ticks came from an unreadable file")
	}
	// The viewer still works, and the next tick rewrites the file.
	m = space(onHeading(m, 0))
	if m.ticks.Len() != 1 {
		t.Fatal("ticking did not work")
	}
	if _, err := progress.Load(path); err != nil {
		t.Fatalf("the file is still unreadable: %v", err)
	}
}

func TestTickSaveFailureIsReported(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := ticksDoc(t)
	m := ticksViewer(t, path)
	// A directory where the tick file goes makes the write fail.
	file, _ := progress.Path(path)
	if err := os.MkdirAll(file, 0o700); err != nil {
		t.Fatal(err)
	}
	m = space(onHeading(m, 0))
	if !strings.Contains(m.flash, "cannot save ticks") {
		t.Fatalf("flash = %q", m.flash)
	}
	if !m.outline.entries[0].ticked {
		t.Fatal("the tick was dropped from the screen")
	}
}

func TestNottyShowsAPlainTick(t *testing.T) {
	defer SetTheme(theme.Dark)
	SetTheme(theme.Notty)
	defer useProfile(startProfile)()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := ticksViewer(t, ticksDoc(t))
	m = space(onHeading(m, 0))
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "✓") {
		t.Fatalf("no tick in the notty view:\n%s", view)
	}
	if colorSGR.MatchString(m.View().Content) {
		t.Fatal("the notty view carries color")
	}
}

// A freshly opened document starts at the top with the cursor on the title
// row, so the first key acts on the top of the document.
func TestViewerStartsWithTheCursorOnTheTitleRow(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := ticksViewer(t, ticksDoc(t))
	if m.outline.sel != -1 {
		t.Fatalf("cursor = %d, want the title row", m.outline.sel)
	}
	if m.content.YOffset() != 0 {
		t.Fatalf("content starts at line %d", m.content.YOffset())
	}
	// Scrolling moves the cursor along with the position, as before.
	m = pressKey(m, runeKey('G'))
	if m.outline.sel < 0 {
		t.Fatal("scrolling did not move the sidebar cursor")
	}
}

// TestTickSitsNextToItsLabel: the tick is in a gutter right before the
// heading's text, not off at the far edge of the sidebar where it is easy to
// miss and does not read as belonging to its row.
func TestTickSitsNextToItsLabel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := onHeading(ticksViewer(t, ticksDoc(t)), 1)
	m = space(onHeading(m, 0)) // tick "One"
	m = onHeading(m, 1)

	var row string
	for _, line := range strings.Split(ansi.Strip(m.outlineView()), "\n") {
		if strings.Contains(line, "✓") {
			row = line
		}
	}
	if row == "" {
		t.Fatalf("no tick in the sidebar:\n%s", ansi.Strip(m.outlineView()))
	}
	runes := []rune(row)
	tick, label := -1, -1
	for i, r := range runes {
		if r == '✓' && tick < 0 {
			tick = i
		}
		if r == '1' && label < 0 { // "1. One"
			label = i
		}
	}
	if tick < 0 || label < 0 {
		t.Fatalf("tick at %d, label at %d in %q", tick, label, row)
	}
	// In the left gutter, and no further from the text than the heading's
	// own indent (two columns for a second-level heading) plus the gutter.
	if tick > 2 || label <= tick || label-tick > 5 {
		t.Fatalf("tick at column %d, label at %d: %q", tick, label, row)
	}
}

// Every heading row reserves the gutter, so labels line up whether or not
// they are ticked.
func TestLabelsLineUpWithAndWithoutTicks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := ticksViewer(t, ticksDoc(t))
	m = space(onHeading(m, 0))
	cols := map[string]int{}
	for _, line := range strings.Split(ansi.Strip(m.outlineView()), "\n") {
		for _, name := range []string{"1. One", "2. Two", "3. Three"} {
			if i := strings.Index(line, name); i >= 0 {
				cols[name] = len([]rune(line[:i]))
			}
		}
	}
	if len(cols) != 3 || cols["1. One"] != cols["2. Two"] || cols["2. Two"] != cols["3. Three"] {
		t.Fatalf("labels do not line up: %v", cols)
	}
}

// TestTickIsVisibleOnEverySurfaceInEveryTheme: a tick that cannot be seen is
// no tick. Each of its three looks keeps 3:1 against what it sits on, in
// every theme. On the selected row the tick shares the highlight's own
// background (Primary), so its mark is a text color chosen to read on
// Primary — green there is ~1:1 in most themes and would hide it.
func TestTickIsVisibleOnEverySurfaceInEveryTheme(t *testing.T) {
	checked := 0
	for _, name := range theme.Names() {
		if name == "auto" || name == "notty" {
			continue
		}
		th, err := theme.Resolve(name, true)
		if err != nil {
			t.Fatal(err)
		}
		tc := tickColors(th)
		// The selected-row tick sits on the highlight itself: its
		// background is Primary, and the mark must read on Primary.
		if tc.selBg != th.Primary {
			t.Errorf("%s: selected-row tick background is %s, want the highlight color %s", name, tc.selBg, th.Primary)
		}
		for what, ratio := range map[string]float64{
			"focused sidebar": theme.Contrast(th.BackgroundElement, tc.element),
			"resting sidebar": theme.Contrast(th.BackgroundPanel, tc.panel),
			"selected row ✓":  theme.Contrast(tc.selBg, tc.selFg),
		} {
			if ratio < tickContrast {
				t.Errorf("%s: %s contrast is %.2f, want at least %.1f", name, what, ratio, tickContrast)
			}
		}
		checked++
	}
	if checked < 15 {
		t.Fatalf("only %d themes checked", checked)
	}
}

// On the selected row the tick shares the highlight's background, so it
// blends into the row: no green cell behind the ✓, and no green block in
// the blank gutter of an unticked highlighted row.
func TestSelectedRowTickSharesHighlightBackground(t *testing.T) {
	defer useProfile(startProfile)()
	SetColorProfile(colorprofile.TrueColor)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := onHeading(ticksViewer(t, ticksDoc(t)), 0) // highlighted, unticked

	greenBg := trueColorSeq(m.theme.Success, true)
	highlightBg := trueColorSeq(m.theme.Primary, true)

	// The unticked highlighted row's blank gutter blends into the row.
	sawHighlighted := false
	for _, line := range strings.Split(m.outlineView(), "\n") {
		if !strings.Contains(ansi.Strip(line), "One") {
			continue
		}
		sawHighlighted = true
		if strings.Contains(line, greenBg) {
			t.Fatalf("unticked highlighted row carries a green cell:\n%q", line)
		}
		if !strings.Contains(line, highlightBg) {
			t.Fatalf("unticked highlighted row is not on the highlight (%s):\n%q", highlightBg, line)
		}
	}
	if !sawHighlighted {
		t.Fatalf("highlighted row not in the sidebar:\n%q", m.outlineView())
	}

	m = space(m) // tick "One"; the cursor stays on it

	found := false
	for _, line := range strings.Split(m.outlineView(), "\n") {
		if !strings.Contains(ansi.Strip(line), "✓") {
			continue
		}
		found = true
		if strings.Contains(line, greenBg) {
			t.Fatalf("ticked highlighted row carries a green cell:\n%q", line)
		}
		if !strings.Contains(line, highlightBg) {
			t.Fatalf("ticked highlighted row is not on the highlight (%s):\n%q", highlightBg, line)
		}
	}
	if !found {
		t.Fatalf("no tick in the sidebar:\n%q", m.outlineView())
	}
}
