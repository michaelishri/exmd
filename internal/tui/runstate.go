package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
)

// runState is what an executed block shows: in its rail bar, in the status
// marker after its label, and in its output box.
type runState int

const (
	runRunning runState = iota
	runDone
	runFailed
)

// clearHold is how long a (re)run keeps its output box cleared, showing only
// the running row, even if the block finishes sooner. Without it a fast
// block that prints the same output again would look as if nothing ran.
// Tests set it to zero.
var clearHold = 200 * time.Millisecond

// spinInterval is the spinner's frame time while any block is running.
// Tests shorten it.
var spinInterval = 100 * time.Millisecond

// spinnerFrames animates the running marker and the running row.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func spinnerFrame(n int) string { return spinnerFrames[n%len(spinnerFrames)] }

// spinTickMsg advances the spinner. Ticks are only scheduled while a block
// runs or holds its cleared box, so an idle viewer does no work.
type spinTickMsg struct{}

func spinTick() tea.Cmd {
	return tea.Tick(spinInterval, func(time.Time) tea.Msg { return spinTickMsg{} })
}

// holding reports whether the block's box is still held clear after a run
// started.
func (st *inlineState) holding(now time.Time) bool {
	return now.Before(st.revealAt)
}

// state is what the block shows now. A block that finished inside its clear
// hold still shows as running until the hold ends, so its box and marker
// change together.
func (st *inlineState) state(now time.Time) runState {
	switch {
	case st.active || st.holding(now):
		return runRunning
	case st.err != nil || st.status != 0 || (st.result != nil && st.result.Interrupted):
		return runFailed
	default:
		return runDone
	}
}

// failure is the short reason shown after ✗.
func (st *inlineState) failure() string {
	switch {
	case st.result != nil && st.result.Interrupted:
		return "stopped"
	case st.err != nil:
		return "error"
	case st.status < 0:
		return "killed"
	default:
		return fmt.Sprintf("exit %d", st.status)
	}
}

// animating reports whether any block shows as running.
func (m *Model) animating(now time.Time) bool {
	for _, st := range m.inline {
		if st != nil && (st.active || st.holding(now)) {
			return true
		}
	}
	return false
}

// startSpinner returns the first tick unless the spinner already runs.
func (m *Model) startSpinner() tea.Cmd {
	if m.spinning {
		return nil
	}
	m.spinning = true
	return spinTick()
}

// advanceSpinner moves the spinner one frame and redraws the blocks that
// show as running, plus any whose clear hold just ended. It schedules the
// next tick only while something is still running.
func (m *Model) advanceSpinner() tea.Cmd {
	now := time.Now()
	m.spin++
	for index, st := range m.inline {
		if st != nil && (st.active || st.holding(now) || st.showsRunning) {
			m.rebuildInlineBox(index)
		}
	}
	m.setContent()
	if m.animating(now) {
		return spinTick()
	}
	m.spinning = false
	return nil
}
