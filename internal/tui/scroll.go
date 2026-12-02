package tui

import (
	"github.com/michaelishri/exmd/internal/config"
)

// scrollStep is how many columns one left or right key moves a block's output.
const scrollStep = 8

// outputRoom is how many cells wide a block's output lines are drawn.
func (m Model) outputRoom(index int) int {
	return max(0, m.content.Width()-1-max(0, m.inlineIndent(index)-1))
}

// outputWidest is the width of the widest output line the block's box
// shows right now, including the line still being written.
func (m Model) outputWidest(index int) int {
	st := m.inline[index]
	if st == nil {
		return 0
	}
	widest := 0
	for _, w := range st.widths[min(m.tailHidden(index), len(st.widths)):] {
		widest = max(widest, w)
	}
	if st.active && st.pending != "" {
		widest = max(widest, lineWidth(cleanOutputLine(st.pending)))
	}
	return widest
}

// outputMaxOffset is the furthest a block's output can scroll: the last
// column of its widest line then sits at the right edge, beside the "‹"
// marker. It is zero when every line fits or when long lines wrap.
func (m Model) outputMaxOffset(index int) int {
	if m.wrapOutput || m.inline[index] == nil {
		return 0
	}
	return max(0, m.outputWidest(index)-m.outputRoom(index))
}

// outputScrollable reports whether the left and right keys would move the
// selected block's output.
func (m Model) outputScrollable() bool {
	return m.blockSel >= 0 && m.validBlock(m.blockSel) && m.outputMaxOffset(m.blockSel) > 0
}

// scrollOutput moves the selected block's output sideways by delta columns,
// stopping at the start and at the end of its widest line. Nothing else on
// the page moves.
func (m *Model) scrollOutput(delta int) {
	index := m.blockSel
	if !m.validBlock(index) {
		return
	}
	st := m.inline[index]
	if st == nil {
		return
	}
	next := clamp(st.xOffset+delta, 0, m.outputMaxOffset(index))
	if next == st.xOffset {
		return
	}
	st.xOffset = next
	m.rebuildInlineBox(index)
	m.setContent()
}

// scrollHint is the footer hint for scrolling the selected block's output.
func (m Model) scrollHint() string {
	if !m.outputScrollable() {
		return ""
	}
	return "←/→ scroll"
}

// toggleWrapOutput flips the wrap_output preference, saves it, and redraws
// every output box at once.
func (m *Model) toggleWrapOutput() {
	next := !m.wrapOutput
	m.wrapOutput = next
	for index := range m.inline {
		m.rebuildInlineBox(index)
	}
	m.setContent()
	// Keep every other saved preference: only this one changes.
	cfg, _ := config.Load()
	cfg.WrapOutput = &next
	if err := saveConfig(cfg); err != nil {
		m.flash = "output wrapping not saved: " + err.Error()
		return
	}
	m.flash = "output wrapping " + onOff(next)
}
