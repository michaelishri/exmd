package tui

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/exec"
	"github.com/michaelishri/exmd/internal/theme"
)

// eventChanBuffer is sized so that a synchronous test driver cannot
// deadlock on a full channel; the live program drains concurrently.
const eventChanBuffer = 4096

// maxEventBatch bounds how many engine events one message carries. A burst
// of output is folded in and drawn once instead of once per chunk.
const maxEventBatch = 1024

// Tea messages for inline block execution. index identifies the block so
// several runs can keep their own output and status.
type inlineEventMsg struct {
	index int
	evs   []exec.Event
}
type inlineDoneMsg struct {
	index  int
	result *exec.RunResult
}

// inlineState is one block's execution in place: its live output, final
// status, and the rendered box shown under the block.
type inlineState struct {
	active    bool
	done      bool
	stale     bool
	lines     []string // complete output lines, the most recent maxBlockLines
	widths    []int    // display width of each line in lines, tabs expanded
	dropped   int      // earlier lines discarded to stay within maxBlockLines
	pending   string   // trailing partial line, raw
	overflow  bool     // pending reached maxLineBytes; the rest of the line is dropped
	urls      []string // cached outputURLs of the stored output
	urlsLines [][]string
	urlsValid bool
	status    int
	result    *exec.RunResult
	err       error
	box       []string   // cached box lines
	rendered  [][]string // rendered rows of each line in lines (several when wrapped)
	boxWidth  int        // width used for rendered
	boxX      int        // sideways offset used for rendered
	boxWrap   bool       // wrapping used for rendered
	boxIndent int        // indent used for rendered
	boxTheme  string     // theme used for rendered
	urlIndex  int        // next URL to copy from this block's output
	warnings  []string   // the engine's notices from the latest run, e.g. an ignored export

	// revealAt ends the clear hold of the latest run: until then the box
	// shows only the running row (see clearHold). showsRunning records
	// that the box was last drawn as running, so it is redrawn once the
	// run and hold are over. rerun marks a run that replaced earlier output.
	revealAt     time.Time
	showsRunning bool
	rerun        bool

	// expanded shows every kept line of a block whose fence limits its
	// output with tail=N (toggled with o).
	expanded bool

	// xOffset is how many columns the output is scrolled to the left, when
	// its long lines are scrolled instead of wrapped.
	xOffset int

	ch       chan exec.Event
	finished chan struct{} // closed when the engine run returns
	cancel   context.CancelFunc

	// session is this run's own engine session, kept only while the run
	// is in flight so no two runs ever share one. baseVars snapshots the
	// variables the run launched with, so its harvest can be merged back
	// as a delta instead of replacing variables other runs changed.
	session  *exec.Session
	baseVars map[string]string
}

// shutdownGrace bounds how long shutdown waits for a cancelled run. The
// engine's worst case is two grace periods (SIGTERM, then SIGKILL) plus the
// harvest, so this is deliberately generous.
var shutdownGrace = 5 * time.Second

// shutdownInline cancels in-flight runs and waits for them to finish before
// closing each run's own session: a Session is not safe for concurrent use,
// and a run's goroutine still owns its session until it returns. Any run
// still active is finalized here, so its partial output and interrupted
// status are in the snapshot written on quit.
func (m *Model) shutdownInline() {
	var active []int
	for index, st := range m.inline {
		if st == nil {
			continue
		}
		if st.cancel != nil {
			st.cancel()
		}
		if st.active && st.finished != nil {
			active = append(active, index)
		}
	}
	for _, index := range active {
		st := m.inline[index]
		finished := waitInline(st, shutdownGrace)
		if !st.active {
			continue // finalized through the normal event pipeline
		}
		if finished && st.result != nil {
			m.finalizeInline(index, st.result) // closes the run's session
			continue
		}
		if finished && st.session != nil {
			// The engine has returned, so its session is safe to close
			// even though no result was recorded.
			st.session.Close()
			st.session = nil
		}
		// An unfinished run still owns st.result and its session; leave
		// both alone rather than race the engine goroutine.
		st.active = false
		st.done = true
		st.err = errors.New("run interrupted on exit")
	}
}

// waitInline waits for a run to return, draining its event channel so a full
// buffer cannot block the engine before it exits. It reports whether the run
// finished within the timeout.
func waitInline(st *inlineState, timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-st.finished:
			return true
		case _, ok := <-st.ch:
			if !ok {
				st.ch = nil
			}
		case <-timer.C:
			return false
		}
	}
}

// inlineActive reports whether any block is currently executing inline.
func (m *Model) inlineActive() bool {
	for _, st := range m.inline {
		if st != nil && st.active {
			return true
		}
	}
	return false
}

// stopActiveRuns cancels every in-flight inline run. The
// engine terminates each block's process group; finalization happens later
// when inlineDoneMsg arrives.
func (m *Model) stopActiveRuns() {
	for _, st := range m.inline {
		if st != nil && st.active && st.cancel != nil {
			st.cancel()
		}
	}
}

// blockActive reports whether one block is currently executing inline.
func (m *Model) blockActive(index int) bool {
	st := m.inline[index]
	return st != nil && st.active
}

// canRunBlock reports whether a new run may start for index: never a
// second copy of a block already running, and — unless multiple runs are
// allowed — never while any other block is running either.
func (m *Model) canRunBlock(index int) bool {
	if index < 0 || m.doc == nil || index >= len(m.doc.Blocks) {
		return false
	}
	if m.blockActive(index) {
		return false
	}
	if !m.allowParallelRuns && m.inlineActive() {
		return false
	}
	return true
}

// stopSelectedRun cancels the selected block's run only, when it is the
// one running. It reports whether anything was cancelled. Other runs in
// flight keep going.
func (m *Model) stopSelectedRun() bool {
	if m.blockSel < 0 {
		return false
	}
	st := m.inline[m.blockSel]
	if st == nil || !st.active {
		return false
	}
	if st.cancel != nil {
		st.cancel()
	}
	return true
}

// stopForEsc is what Esc owns: with multiple runs allowed it stops only
// the selected block; with single runs it stops the one running block,
// whichever block is selected.
func (m *Model) stopForEsc() bool {
	if m.allowParallelRuns {
		return m.stopSelectedRun()
	}
	if !m.inlineActive() {
		return false
	}
	m.stopActiveRuns()
	return true
}

// stateFor returns the persistent execution state for a block.
func (m *Model) stateFor(index int) *inlineState {
	st := m.inline[index]
	if st == nil {
		st = &inlineState{}
		m.inline[index] = st
	}
	return st
}

// beginInlineRun executes the highlighted block in place. The document view
// stays put; output arrives as events and is appended to that block's box.
func (m *Model) beginInlineRun() tea.Cmd {
	index := m.blockSel
	if !m.canRunBlock(index) {
		return nil
	}
	st := m.stateFor(index)
	// The previous output is dropped right away; the box shows the
	// running row until the new output is revealed.
	st.rerun = st.done
	st.revealAt = time.Now().Add(clearHold)
	st.expanded, st.xOffset = false, 0
	st.active, st.done, st.stale = true, false, false
	st.lines, st.widths, st.urlsLines, st.pending, st.result, st.err = nil, nil, nil, "", nil, nil
	st.status, st.box, st.urlIndex = 0, nil, 0
	st.warnings = nil
	st.dropped, st.overflow, st.urlsValid = 0, false, false

	// Every run gets its own session, started from the variables as they
	// stand now. Sequential runs still see earlier blocks' exports,
	// because those were merged back into m.vars when they finished —
	// running #3 then #9 sees #3's WORK. Runs launched together each
	// snapshot the same starting variables and merge their own harvest
	// back when they finish. The first run after a resume starts its
	// session at the saved block cursor instead.
	baseVars := m.runVars()
	opts := exec.Options{Vars: baseVars, HostEnv: m.hostEnv}
	var (
		s   *exec.Session
		err error
	)
	if m.resuming {
		s, err = exec.NewSessionAt(m.doc, opts, m.restoredNext)
	} else {
		s, err = exec.NewSession(m.doc, opts)
	}
	if err != nil {
		st.err, st.active, st.done = err, false, true
		m.rebuildInlineBox(index)
		m.setContent()
		return nil
	}
	m.resuming = false
	st.session = s
	st.baseVars = baseVars
	// A rerun invalidates the saved checkpoint for this block and all later
	// runs; those outputs stay but become stale.
	m.invalidateRunsFor(index)
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	// Show the separator immediately, before the first output event.
	m.rebuildInlineBox(index)
	m.setContent()
	m.sessionStarted = true
	m.saveSession() // record that this run is active

	ch := make(chan exec.Event, eventChanBuffer)
	finished := make(chan struct{})
	st.ch, st.finished = ch, finished
	emit := func(ev exec.Event) { ch <- ev }

	runCmd := func() tea.Msg {
		defer close(finished)
		s.RunBlock(ctx, index, emit)
		st.result = s.Result()
		close(ch)
		return nil
	}
	return tea.Batch(runCmd, m.inlineListenCmd(st, index), m.startSpinner())
}

// inlineListenCmd waits for the next event and takes every further event
// already queued (up to maxEventBatch), then reports completion once the
// channel is drained and closed. This gives the channel a single owner: no
// event can be lost between the listener and finalization.
func (m *Model) inlineListenCmd(st *inlineState, index int) tea.Cmd {
	ch := st.ch
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return inlineDoneMsg{index: index, result: st.result}
		}
		evs := []exec.Event{ev}
		for len(evs) < maxEventBatch {
			select {
			case ev, ok := <-ch:
				if !ok {
					// The next listen reports completion.
					return inlineEventMsg{index: index, evs: evs}
				}
				evs = append(evs, ev)
			default:
				return inlineEventMsg{index: index, evs: evs}
			}
		}
		return inlineEventMsg{index: index, evs: evs}
	}
}

// applyEvent folds one engine observation into a block's output.
func (st *inlineState) applyEvent(ev exec.Event) {
	switch ev.Kind {
	case exec.EventOutput:
		st.write(ev.Data)
	case exec.EventBlockEnd:
		st.status = ev.Status
	case exec.EventWarning:
		st.warnings = append(st.warnings, ev.Message)
	}
}

// warningFlash is the footer text for a block's engine notices: an export that
// was ignored because its name is not in the state file, or a block that left
// no environment behind. Without a state file it says how to keep exports.
func (m *Model) warningFlash(index int) string {
	st := m.stateFor(index)
	if len(st.warnings) == 0 {
		return ""
	}
	text := fmt.Sprintf("block %d: %s", index+1, strings.Join(st.warnings, " · "))
	if m.statePath == "" && strings.Contains(text, "not in the state file") {
		text += " — run with --state to keep exports"
	}
	return text
}

// applyInlineEvents folds a batch of engine observations into a block's
// output and redraws once.
func (m *Model) applyInlineEvents(index int, evs []exec.Event) {
	st := m.stateFor(index)
	if st.done {
		return
	}
	for _, ev := range evs {
		st.applyEvent(ev)
		if ev.Kind == exec.EventVars {
			m.observeVarsDelta(index+1, st.baseVars, ev.Vars)
		}
	}
	if text := m.warningFlash(index); text != "" {
		m.flash = text
	}
	m.rebuildInlineBox(index)
	m.refreshInlineContent(index)
	m.saveSessionThrottled()
}

// finalizeInline records one block's outcome and flushes trailing output.
// The listener has already drained the event channel at this point.
func (m *Model) finalizeInline(index int, result *exec.RunResult) {
	st := m.stateFor(index)
	st.flush()
	st.result = result
	st.active = false
	st.done = true
	if st.session != nil {
		st.session.Close()
		st.session = nil
	}
	if st.rerun {
		m.flash = fmt.Sprintf("block %d rerun — output replaced", index+1)
		if text := m.warningFlash(index); text != "" {
			m.flash += " — " + text
		}
	}
	m.recordRun(index)
	m.rebuildInlineBox(index)
	m.refreshInlineContent(index)
	m.saveSession()
}

// refreshInlineContent re-sets the viewport content when output grows,
// following the bottom when the reader was already there.
func (m *Model) refreshInlineContent(index int) {
	was := m.content.AtBottom()
	m.setContent()
	if was {
		m.content.GotoBottom()
		return
	}
	// A run whose output is streaming into the selected block keeps its
	// last output row visible, scrolling only as far as necessary.
	if m.blockSel != index || !m.validBlock(index) {
		return
	}
	st := m.stateFor(index)
	if len(st.box) == 0 {
		return
	}
	last := m.displayLine(m.out.Blocks[index].End-1) + len(st.box)
	want := clamp(last-m.content.Height()+1, 0, m.maxScroll())
	if m.content.YOffset() < want {
		m.content.SetYOffset(want)
	}
}

// rebuildInlineBox renders a block's output box: a single hairline separates
// its code from the output, with neither area outlined.
func (m *Model) rebuildInlineBox(index int) {
	st := m.stateFor(index)
	if !st.active && !st.done {
		st.box = nil
		return
	}
	w := m.content.Width()
	indent := m.inlineIndent(index)
	wrap := m.wrapOutput
	room := m.outputRoom(index)
	st.xOffset = clamp(st.xOffset, 0, m.outputMaxOffset(index))
	// A resize, a theme change, a scroll or a new run invalidates the
	// rendered rows. Otherwise only the lines added since the last event
	// need styling (write drops rendered rows together with the lines they
	// show).
	if st.boxWidth != w || st.boxIndent != indent || st.boxTheme != m.theme.Name ||
		st.boxX != st.xOffset || st.boxWrap != wrap || len(st.rendered) > len(st.lines) {
		st.rendered = nil
		st.boxWidth, st.boxIndent, st.boxTheme = w, indent, m.theme.Name
		st.boxX, st.boxWrap = st.xOffset, wrap
	}

	surface := lipgloss.NewStyle().Background(lipgloss.Color(string(m.theme.ExecPanel)))
	body := surface.Foreground(lipgloss.Color(string(m.theme.Text)))
	muted := surface.Foreground(lipgloss.Color(string(m.theme.TextMuted)))
	prefix := strings.Repeat(" ", max(0, indent-1)) // one plain column is already there
	row := func(style lipgloss.Style, text string) string {
		return " " + style.Render(prefix+fitCells(text, room))
	}
	// outputRows draws one output line: wrapped onto as many rows as it
	// needs, or as a single row showing the part from the sideways offset.
	outputRows := func(line string) []string {
		if wrap {
			parts := wrapCells(line, room)
			rows := make([]string, len(parts))
			for i, part := range parts {
				rows[i] = row(body, part)
			}
			return rows
		}
		return []string{" " + body.Render(prefix) + scrollWindow(line, st.xOffset, room, body, muted)}
	}
	for i := len(st.rendered); i < len(st.lines); i++ {
		st.rendered = append(st.rendered, outputRows(st.lines[i]))
	}

	now := time.Now()
	running := st.state(now) == runRunning
	st.showsRunning = running
	lines := make([]string, 0, len(st.rendered)+5)
	lines = append(lines, " "+m.styles.execEdge.Render(strings.Repeat("─", max(0, w-1))))
	// While the clear hold lasts the box shows no output at all, so a
	// rerun visibly replaces what was there even when it prints the same.
	if !st.holding(now) {
		visible := st.rendered
		if hidden := m.tailHidden(index); hidden > 0 {
			// tail=N: only the last N lines, with the rest one key away.
			visible = st.rendered[len(st.rendered)-m.doc.Blocks[index].Tail():]
			lines = append(lines, row(muted, fmt.Sprintf("… %d earlier line(s) — o to show all", hidden+st.dropped)))
		} else if st.dropped > 0 {
			lines = append(lines, row(muted, fmt.Sprintf("… %d earlier line(s) not shown", st.dropped)))
		}
		for _, rows := range visible {
			lines = append(lines, rows...)
		}
		if st.active && (st.pending != "" || st.overflow) {
			// The line still being written, e.g. a progress bar.
			lines = append(lines, outputRows(cleanOutputLine(st.pending))...)
		}
	}
	if running {
		lines = append(lines, row(muted, spinnerFrame(m.spin)+" running…"))
	}
	lines = append(lines, " "+body.Render(strings.Repeat(" ", max(0, w-1))))
	st.box = lines
}

// inlineIndent returns the leading-column count of a block's code text so
// its output lines can line up with it.
func (m Model) inlineIndent(index int) int {
	if !m.validBlock(index) {
		return 2
	}
	bm := m.out.Blocks[index]
	for i := bm.Line + 1; i < bm.End; i++ {
		l := ansi.Strip(m.out.Lines[i])
		if strings.TrimSpace(l) != "" {
			return len(l) - len(strings.TrimLeft(l, " "))
		}
	}
	return 2
}

// inlineInsertions returns the rendered line positions (after each block's
// last line) where output boxes are spliced, in document order.
func (m Model) inlineInsertions() [][]string {
	if m.out == nil {
		return nil
	}
	type insertion struct {
		at    int
		lines []string
	}
	var items []insertion
	for index, st := range m.inline {
		if st == nil || len(st.box) == 0 || !m.validBlock(index) {
			continue
		}
		box := st.box
		if index == m.blockSel {
			box = m.tintSelected(box)
		}
		items = append(items, insertion{at: m.out.Blocks[index].End - 1, lines: box})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].at < items[j].at })

	inserts := make([][]string, len(m.out.Lines))
	for _, it := range items {
		inserts[it.at] = it.lines
	}
	return inserts
}

// tintSelected moves an output box from the normal executable shade to the
// selected one, so the selected block reads as one piece with its output.
// The box is cached per block, so the swap happens on a copy.
func (m Model) tintSelected(box []string) []string {
	if !m.colorEnabled() || len(box) == 0 {
		return box
	}
	from, to := bgParams(m.theme.ExecPanel), bgParams(m.theme.ExecSelected())
	if from == "" || to == "" || from == to {
		return box
	}
	out := make([]string, len(box))
	for i, line := range box {
		out[i] = strings.ReplaceAll(line, from, to)
	}
	// The separator is the box's first row; it gets its own, stronger tone.
	out[0] = " " + m.styles.execEdgeSelected.Render(strings.Repeat("─", max(0, m.content.Width()-1)))
	return out
}

// bgParams is the SGR parameter text for a true-color background, as
// lipgloss writes it.
func bgParams(c theme.Color) string {
	r, g, b, a := lipgloss.Color(string(c)).RGBA()
	if a == 0 {
		return ""
	}
	return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
}
