package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/exec"
	"github.com/michaelishri/exmd/internal/theme"
)

const scrollViewWidth = 80

var (
	keyRight = tea.KeyPressMsg{Code: tea.KeyRight}
	keyLeft  = tea.KeyPressMsg{Code: tea.KeyLeft}
)

// scrollDoc opens a document of three blocks: the first prints one very long
// line then a short one, the second prints only short lines, the third is a
// tail=2 block with a long line first and short lines after it. The viewer
// is 80 columns wide with the sidebar hidden, and block 0 is selected.
func scrollDoc(t *testing.T) Model {
	t.Helper()
	settingsConfig(t, nil)
	src := "# Scroll\n\n" +
		"```bash exec\nL=$(printf 'x%.0s' $(seq 1 200)); echo \"start $L END\"; echo short\n```\n\n" +
		"```bash exec\necho one; echo two\n```\n\n" +
		"```bash exec tail=2\nL=$(printf 'y%.0s' $(seq 1 200)); echo \"$L\"; echo a; echo b\n```\n"
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, scrollViewWidth, 40, path, nil)
	m = pressKey(m, runeKey('`'))
	if m.blockSel != 0 {
		t.Fatalf("test setup: blockSel = %d", m.blockSel)
	}
	return m
}

// runBlock runs block index to completion and leaves it selected.
func runBlock(t *testing.T, m Model, index int) Model {
	t.Helper()
	m.selectBlock(index)
	return runSelectedBlock(t, m)
}

func outBoxRows(m Model, index int) []string {
	var rows []string
	for _, r := range m.inline[index].box {
		rows = append(rows, ansi.Strip(r))
	}
	return rows
}

// assertBoxWidths fails unless every row of the block's box is exactly as
// wide as the content pane: nothing is cut mid-character or left short.
func assertBoxWidths(t *testing.T, m Model, index int) {
	t.Helper()
	for i, r := range outBoxRows(m, index) {
		if w := ansi.StringWidth(r); w != m.content.Width() {
			t.Fatalf("row %d is %d cells wide, want %d: %q", i, w, m.content.Width(), r)
		}
	}
}

// outputRow returns the stripped row of block index's box that holds text.
func outputRow(t *testing.T, m Model, index int, text string) string {
	t.Helper()
	for _, r := range outBoxRows(m, index) {
		if strings.Contains(r, text) {
			return r
		}
	}
	t.Fatalf("no row contains %q:\n%s", text, boxText(m, index))
	return ""
}

func TestScrollRightRevealsTheRestOfALongLine(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	first := outBoxRows(m, 0)[1]
	if !strings.Contains(first, "start") || !strings.HasSuffix(strings.TrimRight(first, " "), "›") {
		t.Fatalf("a long line should end in ›:\n%q", first)
	}
	if strings.Contains(first, "‹") {
		t.Fatalf("an unscrolled line has no ‹: %q", first)
	}

	m = pressKey(m, keyRight)
	if m.inline[0].xOffset != scrollStep {
		t.Fatalf("xOffset = %d, want %d", m.inline[0].xOffset, scrollStep)
	}
	row := outBoxRows(m, 0)[1]
	if !strings.Contains(row, "‹") || strings.Contains(row, "start") {
		t.Fatalf("after one step the row should be scrolled: %q", row)
	}
	assertBoxWidths(t, m, 0)
}

func TestScrollStopsAtBothEnds(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyLeft)
	if m.inline[0].xOffset != 0 {
		t.Fatalf("left at the start moved to %d", m.inline[0].xOffset)
	}
	for i := 0; i < 100; i++ {
		m = pressKey(m, keyRight)
	}
	max := m.outputMaxOffset(0)
	if max == 0 || m.inline[0].xOffset != max {
		t.Fatalf("xOffset = %d, want the end at %d", m.inline[0].xOffset, max)
	}
	row := outBoxRows(m, 0)[1]
	if !strings.HasSuffix(strings.TrimRight(row, " "), "END") || strings.Contains(row, "›") {
		t.Fatalf("the end of the line should show whole, with no ›: %q", row)
	}
	if !strings.HasPrefix(strings.TrimLeft(row, " "), "‹") {
		t.Fatalf("a scrolled line starts with ‹: %q", row)
	}
	assertBoxWidths(t, m, 0)

	for i := 0; i < 100; i++ {
		m = pressKey(m, keyLeft)
	}
	if m.inline[0].xOffset != 0 {
		t.Fatalf("xOffset = %d after scrolling back, want 0", m.inline[0].xOffset)
	}
	if !strings.Contains(outBoxRows(m, 0)[1], "start") {
		t.Fatal("the start of the line is not back")
	}
}

func TestScrollHAndLBehaveLikeTheArrows(t *testing.T) {
	arrows := runBlock(t, scrollDoc(t), 0)
	letters := runBlock(t, scrollDoc(t), 0)
	for _, step := range []struct{ arrow, letter tea.KeyMsg }{
		{keyRight, runeKey('l')}, {keyRight, runeKey('l')}, {keyLeft, runeKey('h')}, {keyLeft, runeKey('h')}, {keyLeft, runeKey('h')},
		{keyRight, runeKey('l')},
	} {
		arrows = pressKey(arrows, step.arrow)
		letters = pressKey(letters, step.letter)
		if a, l := arrows.inline[0].xOffset, letters.inline[0].xOffset; a != l {
			t.Fatalf("arrow offset %d, letter offset %d", a, l)
		}
		if strings.Join(outBoxRows(arrows, 0), "\n") != strings.Join(outBoxRows(letters, 0), "\n") {
			t.Fatal("arrow and letter keys drew different boxes")
		}
	}
}

func TestScrollOnlyMovesTheSelectedBlocksOutput(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 1)
	m = runBlock(t, m, 2)
	m = runBlock(t, m, 0)
	otherBoxes := []string{boxText(m, 1), boxText(m, 2)}
	before := ansi.Strip(m.out.Lines[m.out.Blocks[0].Line])
	view := ansi.Strip(m.content.View())

	m = pressKey(m, keyRight)
	m = pressKey(m, keyRight)
	if m.inline[0].xOffset == 0 {
		t.Fatal("the selected block did not scroll")
	}
	for i, idx := range []int{1, 2} {
		if got := boxText(m, idx); got != otherBoxes[i] {
			t.Fatalf("block %d's output moved:\nbefore:\n%s\nafter:\n%s", idx, otherBoxes[i], got)
		}
		if m.inline[idx].xOffset != 0 {
			t.Fatalf("block %d offset = %d", idx, m.inline[idx].xOffset)
		}
	}
	if after := ansi.Strip(m.out.Lines[m.out.Blocks[0].Line]); after != before {
		t.Fatal("the code moved")
	}
	// The pane is the same everywhere except the scrolled output row.
	changed := 0
	old, now := strings.Split(view, "\n"), strings.Split(ansi.Strip(m.content.View()), "\n")
	if len(old) != len(now) {
		t.Fatalf("view height changed: %d -> %d", len(old), len(now))
	}
	for i := range old {
		if old[i] != now[i] {
			changed++
		}
	}
	// The long line moved, and the short line below it scrolled out of view.
	if changed != 2 {
		t.Fatalf("%d rows of the page changed, want only block 0's two output rows", changed)
	}
}

func TestScrollDoesNothingForShortOutput(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 1)
	before := boxText(m, 1)
	if m.outputScrollable() || strings.Contains(m.keyHints(), "scroll") {
		t.Fatalf("short output offers scrolling: %q", m.keyHints())
	}
	for _, k := range []tea.KeyMsg{keyRight, keyLeft, runeKey('l'), runeKey('h')} {
		m = pressKey(m, k)
	}
	if m.inline[1].xOffset != 0 || boxText(m, 1) != before {
		t.Fatal("keys moved output that fits")
	}
	if strings.Contains(boxText(m, 1), "›") || strings.Contains(boxText(m, 1), "‹") {
		t.Fatal("short output shows scroll markers")
	}
}

func TestScrollDoesNothingBeforeABlockHasRun(t *testing.T) {
	m := scrollDoc(t)
	m = pressKey(m, keyRight)
	m = pressKey(m, runeKey('l'))
	if st := m.inline[0]; st != nil && st.xOffset != 0 {
		t.Fatalf("offset = %d on a block with no output", st.xOffset)
	}
}

func TestScrollKeysDoNothingWithoutASelectedBlock(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.blockSel >= 0 {
		t.Fatal("test setup: block still selected")
	}
	before := ansi.Strip(m.content.View())
	for _, k := range []tea.KeyMsg{keyRight, keyLeft, runeKey('l'), runeKey('h')} {
		m = pressKey(m, k)
	}
	if m.inline[0].xOffset != 0 {
		t.Fatalf("output moved with no block selected: %d", m.inline[0].xOffset)
	}
	if ansi.Strip(m.content.View()) != before {
		t.Fatal("the page moved sideways")
	}
}

func TestScrollFooterHint(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	if !strings.Contains(m.keyHints(), "←/→ scroll") {
		t.Fatalf("hints = %q", m.keyHints())
	}
	m = runBlock(t, m, 1)
	if strings.Contains(m.keyHints(), "scroll") {
		t.Fatalf("the hint stays for a block that fits: %q", m.keyHints())
	}
}

func TestScrollResetsOnRerun(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyRight)
	m = pressKey(m, keyRight)
	m = runSelectedBlock(t, m)
	if m.inline[0].xOffset != 0 {
		t.Fatalf("offset = %d after a rerun", m.inline[0].xOffset)
	}
	if !strings.Contains(outBoxRows(m, 0)[1], "start") {
		t.Fatal("the rerun does not start at the line's beginning")
	}
}

func TestScrollKeepsWideCharactersAndTabsWhole(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	st := m.inline[0]
	st.lines, st.widths, st.rendered = nil, nil, nil
	st.write([]byte(strings.Repeat("日本語", 40) + "\n"))
	st.write([]byte("a\tb\tc " + strings.Repeat("🙂x", 50) + "\n"))
	st.write([]byte(strings.Repeat("\t", 12) + "tail\n"))
	m.rebuildInlineBox(0)
	for off := 0; off <= m.outputMaxOffset(0)+scrollStep; off++ {
		st.xOffset = off
		m.rebuildInlineBox(0)
		assertBoxWidths(t, m, 0)
		for _, r := range outBoxRows(m, 0) {
			if strings.ContainsRune(r, '\t') || strings.ContainsRune(r, '\uFFFD') {
				t.Fatalf("offset %d: unexpanded tab or broken character: %q", off, r)
			}
		}
	}
	st.lines, st.widths, st.rendered = nil, nil, nil
	st.write([]byte(strings.Repeat("\t", 12) + "tail\n"))
	st.xOffset = m.outputMaxOffset(0)
	m.rebuildInlineBox(0)
	if !strings.Contains(strings.Join(outBoxRows(m, 0), "\n"), "tail") {
		t.Fatal("a line made of tabs cannot be scrolled to its end")
	}
}

func TestScrollReachesTheMarkerOfAnOverlongLine(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 1)
	st := m.inline[1]
	st.write([]byte(strings.Repeat("z", maxLineBytes+500) + "\n"))
	m.rebuildInlineBox(1)
	m.blockSel = 1
	if got := st.widths[len(st.widths)-1]; got != maxLineBytes+1 {
		t.Fatalf("stored width = %d, want %d (the cut line plus …)", got, maxLineBytes+1)
	}
	m.scrollOutput(1 << 20)
	row := outputRow(t, m, 1, "z")
	if !strings.HasSuffix(strings.TrimRight(row, " "), "…") {
		t.Fatalf("the cut line's … marker is out of reach: %q", row)
	}
	assertBoxWidths(t, m, 1)
}

func TestScrollRespectsTailAndExpand(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 2)
	if m.inline[2].xOffset != 0 || m.outputMaxOffset(2) != 0 {
		t.Fatalf("the long line is hidden by tail=2, nothing should scroll (max %d)", m.outputMaxOffset(2))
	}
	if m.outputScrollable() {
		t.Fatal("hidden lines make the block scrollable")
	}
	m = pressKey(m, runeKey('o'))
	if m.outputMaxOffset(2) == 0 || !m.outputScrollable() {
		t.Fatal("after o the long line counts")
	}
	m = pressKey(m, keyRight)
	if m.inline[2].xOffset == 0 {
		t.Fatal("expanded block did not scroll")
	}
	m = pressKey(m, runeKey('o'))
	if m.inline[2].xOffset != 0 {
		t.Fatalf("collapsing left offset %d with nothing wide to show", m.inline[2].xOffset)
	}
	assertBoxWidths(t, m, 2)
}

func TestScrollIsClampedWhenTheWindowGrows(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m.scrollOutput(1 << 20)
	atEnd := m.inline[0].xOffset
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 85, Height: 40})
	m = mm.(Model)
	if got, max := m.inline[0].xOffset, m.outputMaxOffset(0); got > max || got >= atEnd {
		t.Fatalf("offset %d after growing to 85 columns (max %d, was %d)", got, max, atEnd)
	}
	assertBoxWidths(t, m, 0)

	mm, _ = m.Update(tea.WindowSizeMsg{Width: 400, Height: 40})
	m = mm.(Model)
	if m.inline[0].xOffset != 0 || m.outputScrollable() {
		t.Fatalf("a wide window shows the whole line: offset %d", m.inline[0].xOffset)
	}
	if strings.Contains(boxText(m, 0), "›") || strings.Contains(boxText(m, 0), "‹") {
		t.Fatal("markers remain on a line that fits")
	}
}

func TestScrollSurvivesAShrinkingWindow(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyRight)
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	m = mm.(Model)
	assertBoxWidths(t, m, 0)
	m.scrollOutput(1 << 20)
	assertBoxWidths(t, m, 0)
	if !strings.Contains(outBoxRows(m, 0)[1], "END") {
		t.Fatalf("cannot reach the end in a narrow window: %q", outBoxRows(m, 0)[1])
	}
}

func TestScrollWhileOutputStreamsIn(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyRight)
	off := m.inline[0].xOffset
	st := m.inline[0]
	st.done, st.active = false, true

	long := strings.Repeat("n", 300)
	m.applyInlineEvents(0, []exec.Event{{Kind: exec.EventOutput, Data: []byte(long + "\nfresh\n" + long)}})
	if st.xOffset != off {
		t.Fatalf("new output changed the offset: %d -> %d", off, st.xOffset)
	}
	assertBoxWidths(t, m, 0)
	rows := outBoxRows(m, 0)
	if !strings.Contains(rows[len(rows)-3], "‹") {
		t.Fatalf("the line still being written must scroll with the rest: %q", rows[len(rows)-3])
	}
	if strings.Contains(strings.Join(rows, "\n"), "fresh") {
		t.Fatal("a short new line scrolled past should be blank, not shown from column 0")
	}
	// The line still being written counts toward how far it can scroll.
	if m.outputMaxOffset(0) < 300-m.outputRoom(0) {
		t.Fatalf("max offset %d ignores the unfinished line", m.outputMaxOffset(0))
	}
}

func TestScrollCopyStillGivesTheWholeOutput(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyRight)
	m = pressKey(m, keyRight)
	text := m.inline[0].copiedText()
	if !strings.Contains(text, "start") || !strings.Contains(text, "END") || strings.Contains(text, "‹") || strings.Contains(text, "›") {
		t.Fatalf("copied text is not the whole, unmarked output: %q", text)
	}
}

func TestScrollKeepsTheSelectedTint(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyRight)
	selected := trueColorSeq(m.theme.ExecSelected(), true)
	var row string
	for _, line := range strings.Split(m.content.View(), "\n") {
		if strings.Contains(ansi.Strip(line), "‹") {
			row = line
		}
	}
	if row == "" {
		t.Fatal("scrolled row not found")
	}
	if !strings.Contains(row, selected) {
		t.Fatalf("the scrolled row lost the selected block's shade: %q", row)
	}
}

// --- wrapping ---------------------------------------------------------

func wrapViewer(t *testing.T, wrap bool) Model {
	t.Helper()
	m := scrollDoc(t)
	if wrap {
		m.wrapOutput = true
	}
	return m
}

func TestWrapIsOffByDefault(t *testing.T) {
	settingsConfig(t, nil)
	if wrapViewer(t, false).wrapOutput {
		t.Fatal("wrapping should be off unless turned on")
	}
	if (config.Config{}).WrapOutputEnabled() {
		t.Fatal("an empty config turns wrapping on")
	}
}

func TestWrapIsReadFromTheConfigOnStart(t *testing.T) {
	on := true
	settingsConfig(t, &config.Config{WrapOutput: &on})
	src := "# T\n\n```bash exec\necho hi\n```\n"
	path := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if m := newViewerFromDoc(t, 80, 30, path, nil); !m.wrapOutput {
		t.Fatal("wrap_output: true was not applied at start")
	}
}

func TestWrapSplitsLongLinesAcrossRows(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 0)
	rows := outBoxRows(m, 0)
	text := strings.Join(rows, "")
	if strings.Contains(text, "›") || strings.Contains(text, "‹") {
		t.Fatalf("wrapped output shows scroll markers:\n%s", boxText(m, 0))
	}
	joined := strings.Join(strings.Fields(strings.Join(rows[1:], "")), "")
	if !strings.Contains(joined, "END") || strings.Count(joined, "x") != 200 {
		t.Fatalf("wrapping lost text:\n%s", boxText(m, 0))
	}
	// 204 characters need 3 rows at this width; "short" follows on its own.
	if len(rows) < 1+3+1+1 {
		t.Fatalf("expected the long line on several rows:\n%s", boxText(m, 0))
	}
	assertBoxWidths(t, m, 0)
	if m.outputScrollable() || strings.Contains(m.keyHints(), "scroll") {
		t.Fatal("scrolling is offered while wrapping")
	}
}

func TestWrapDisablesTheArrowKeys(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 0)
	before := boxText(m, 0)
	for _, k := range []tea.KeyMsg{keyRight, keyLeft, runeKey('l'), runeKey('h')} {
		m = pressKey(m, k)
	}
	if m.inline[0].xOffset != 0 || boxText(m, 0) != before {
		t.Fatal("arrow keys moved wrapped output")
	}
}

func TestWrapKeepsWideCharactersWhole(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 1)
	st := m.inline[1]
	st.write([]byte(strings.Repeat("日本語", 40) + "\na\tb\tc " + strings.Repeat("🙂x", 50) + "\n\n"))
	m.rebuildInlineBox(1)
	assertBoxWidths(t, m, 1)
	box := strings.Join(outBoxRows(m, 1), "")
	if strings.ContainsRune(box, '\uFFFD') || strings.ContainsRune(box, '\t') {
		t.Fatal("wrapping broke a character or left a tab")
	}
	if strings.Count(box, "日") != 40 || strings.Count(box, "🙂") != 50 {
		t.Fatalf("wrapping dropped or duplicated characters:\n%s", boxText(m, 1))
	}
}

func TestWrapKeepsEmptyLines(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 1)
	st := m.inline[1]
	st.write([]byte("\n\nlast\n"))
	m.rebuildInlineBox(1)
	if len(st.rendered) != len(st.lines) {
		t.Fatalf("%d rendered entries for %d lines", len(st.rendered), len(st.lines))
	}
	for i, rows := range st.rendered {
		if len(rows) == 0 {
			t.Fatalf("line %d (%q) has no rows", i, st.lines[i])
		}
	}
}

func TestWrapTailCountsLinesNotRows(t *testing.T) {
	m := wrapViewer(t, true)
	m.selectBlock(2)
	m = runSelectedBlock(t, m)
	text := boxText(m, 2)
	if !strings.Contains(text, "… 1 earlier line(s) — o to show all") {
		t.Fatalf("tail=2 should hide exactly one line:\n%s", text)
	}
	if strings.Contains(text, "y") {
		t.Fatalf("the hidden long line shows through:\n%s", text)
	}
	m = pressKey(m, runeKey('o'))
	if strings.Count(strings.Join(outBoxRows(m, 2), ""), "y") != 200 {
		t.Fatalf("expanded tail lost wrapped rows:\n%s", boxText(m, 2))
	}
	assertBoxWidths(t, m, 2)
}

func TestWrapKeepsTheLineLimit(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 1)
	st := m.inline[1]
	long := strings.Repeat("w", 200) + "\n"
	for i := 0; i < maxBlockLines+100; i++ {
		st.write([]byte(long))
		if i%50 == 0 {
			m.rebuildInlineBox(1)
		}
	}
	m.rebuildInlineBox(1)
	if len(st.lines) != maxBlockLines || len(st.rendered) != len(st.lines) {
		t.Fatalf("%d lines, %d rendered entries; want %d each", len(st.lines), len(st.rendered), maxBlockLines)
	}
	if !strings.Contains(boxText(m, 1), "earlier line(s) not shown") {
		t.Fatal("the dropped-lines row is missing")
	}
	assertBoxWidths(t, m, 1)
}

func TestWrapResizeRewraps(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 0)
	narrow := len(outBoxRows(m, 0))
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 40})
	m = mm.(Model)
	if got := len(outBoxRows(m, 0)); got <= narrow {
		t.Fatalf("a narrower window should need more rows: %d -> %d", narrow, got)
	}
	assertBoxWidths(t, m, 0)
	mm, _ = m.Update(tea.WindowSizeMsg{Width: 300, Height: 40})
	m = mm.(Model)
	if got := len(outBoxRows(m, 0)); got >= narrow {
		t.Fatalf("a wide window should need fewer rows: %d -> %d", narrow, got)
	}
	assertBoxWidths(t, m, 0)
}

func TestWrapStreamingOutputWraps(t *testing.T) {
	m := runBlock(t, wrapViewer(t, true), 1)
	st := m.inline[1]
	st.done, st.active = false, true
	m.applyInlineEvents(1, []exec.Event{{Kind: exec.EventOutput, Data: []byte(strings.Repeat("p", 250))}})
	rows := outBoxRows(m, 1)
	if strings.Count(strings.Join(rows, ""), "p") != 250 {
		t.Fatalf("the unfinished line was cut:\n%s", boxText(m, 1))
	}
	assertBoxWidths(t, m, 1)
}

// --- the setting ------------------------------------------------------

func wrapRow(t *testing.T, m Model) Model {
	t.Helper()
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if m.settings.menuRow != menuRowWrap {
		t.Fatalf("menuRow = %d, want the wrap row", m.settings.menuRow)
	}
	return m
}

func TestSettingsWrapToggleSavesAndApplies(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := runBlock(t, scrollDoc(t), 0)
	read := settingsConfigKeep(t)
	if strings.Contains(boxText(m, 0), "›") == false {
		t.Fatal("test setup: expected a scrollable box")
	}

	m = pressKey(m, runeKey(','))
	if !strings.Contains(ansi.Strip(m.View().Content), "Wrap output: off") {
		t.Fatal("the row should start off")
	}
	m = wrapRow(t, m)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.wrapOutput || !m.settings.open || m.settings.page != settingsMenu {
		t.Fatal("toggling must switch wrapping on and keep the menu open")
	}
	if c := read(); !c.WrapOutputEnabled() || c.WrapOutput == nil {
		t.Fatalf("wrap_output not saved as true: %+v", c)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Wrap output: on") {
		t.Fatal("the row does not show on")
	}
	if !strings.Contains(m.flash, "on") || strings.Contains(m.flash, "next time") {
		t.Fatalf("flash = %q: the change applies at once", m.flash)
	}
	if strings.Contains(boxText(m, 0), "›") || len(outBoxRows(m, 0)) < 6 {
		t.Fatalf("the existing output box was not redrawn wrapped:\n%s", boxText(m, 0))
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.wrapOutput || read().WrapOutputEnabled() {
		t.Fatal("a second toggle did not turn wrapping off")
	}
	if c := read(); c.WrapOutput == nil || *c.WrapOutput {
		t.Fatalf("the saved value should be an explicit false: %+v", c)
	}
	if !strings.Contains(boxText(m, 0), "›") {
		t.Fatal("the box did not go back to scrolling")
	}
}

func TestSettingsWrapRedrawsEveryBlock(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = runBlock(t, m, 1)
	st := m.inline[1]
	st.write([]byte(strings.Repeat("q", 200) + "\n"))
	m.rebuildInlineBox(1)
	if !strings.Contains(boxText(m, 1), "›") {
		t.Fatal("test setup: block 1 should scroll")
	}
	m = pressKey(m, runeKey(','))
	m = wrapRow(t, m)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, idx := range []int{0, 1} {
		if strings.Contains(boxText(m, idx), "›") {
			t.Fatalf("block %d was not redrawn wrapped:\n%s", idx, boxText(m, idx))
		}
	}
}

func TestSettingsWrapResetsStaleScrollOffset(t *testing.T) {
	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, keyRight)
	m = pressKey(m, runeKey(','))
	m = wrapRow(t, m)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if strings.Contains(boxText(m, 0), "‹") {
		t.Fatalf("wrapped output still shows the scrolled marker:\n%s", boxText(m, 0))
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.inline[0].xOffset != 0 {
		t.Fatalf("offset = %d after wrapping and scrolling again", m.inline[0].xOffset)
	}
}

func TestSettingsWrapKeepsOtherPreferences(t *testing.T) {
	defer SetTheme(theme.Dark)
	off := false
	read := settingsConfig(t, &config.Config{Theme: "dark", SaveSessions: &off, LoadEnvFile: &off})
	m := pressKey(newViewer(t, 120, 40), runeKey(','))
	m = wrapRow(t, m)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	c := read()
	if c.Theme != "dark" || c.SessionsEnabled() || c.EnvFileEnabled() || !c.WrapOutputEnabled() {
		t.Fatalf("config after toggle = %+v", c)
	}
}

func TestThemeAndEnvToggleKeepTheWrapPreference(t *testing.T) {
	defer SetTheme(theme.Dark)
	on := true
	read := settingsConfig(t, &config.Config{WrapOutput: &on})
	m := pressKey(newViewer(t, 120, 40), runeKey(','))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // .env off
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // theme page
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if c := read(); !c.WrapOutputEnabled() || c.EnvFileEnabled() || c.Theme == "" {
		t.Fatalf("config = %+v: the wrap preference was lost", c)
	}
}

func TestSettingsWrapSaveFailure(t *testing.T) {
	defer SetTheme(theme.Dark)
	old := saveConfig
	defer func() { saveConfig = old }()
	saveConfig = func(config.Config) error { return errors.New("disk full") }

	m := runBlock(t, scrollDoc(t), 0)
	m = pressKey(m, runeKey(','))
	m = wrapRow(t, m)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(m.flash, "not saved") || !strings.Contains(m.flash, "disk full") {
		t.Fatalf("flash = %q, want a save warning", m.flash)
	}
	if !m.wrapOutput || !strings.Contains(ansi.Strip(m.View().Content), "Wrap output: on") {
		t.Fatal("the choice should still apply for this session")
	}
}

func TestSettingsWrapFooterHints(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := wrapRow(t, openSettings(t))
	if got := m.settingsFooterText(); got != "↑↓ move · enter toggle · esc close" {
		t.Fatalf("wrap row hints = %q", got)
	}
}

// settingsConfigKeep reads back the config of the current test directory
// without resetting it.
func settingsConfigKeep(t *testing.T) func() config.Config {
	t.Helper()
	return func() config.Config {
		t.Helper()
		c, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
}
