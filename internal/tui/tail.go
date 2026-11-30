package tui

import "fmt"

// tailHidden is how many kept output lines a block's tail=N limit hides
// right now: zero when the block has no limit, is expanded, or has no more
// lines than the limit.
func (m Model) tailHidden(index int) int {
	st := m.inline[index]
	if st == nil || st.expanded || index < 0 || index >= len(m.doc.Blocks) {
		return 0
	}
	tail := m.doc.Blocks[index].Tail()
	if tail == 0 || len(st.lines) <= tail {
		return 0
	}
	return len(st.lines) - tail
}

// tailExpandable reports whether o would reveal or collapse anything for the
// block: it has a tail=N limit and more kept lines than N.
func (m Model) tailExpandable(index int) bool {
	st := m.inline[index]
	if st == nil || index < 0 || index >= len(m.doc.Blocks) {
		return false
	}
	tail := m.doc.Blocks[index].Tail()
	return tail > 0 && len(st.lines) > tail
}

// toggleTail switches the selected block between its last N lines and all
// of its kept output.
func (m *Model) toggleTail() {
	index := m.blockSel
	if !m.validBlock(index) {
		return
	}
	tail := m.doc.Blocks[index].Tail()
	if tail == 0 {
		m.flash = "this block shows all of its output (add tail=N to its fence to limit it)"
		return
	}
	if !m.tailExpandable(index) {
		m.flash = fmt.Sprintf("nothing hidden — the block has at most %d line(s) of output", tail)
		return
	}
	st := m.stateFor(index)
	st.expanded = !st.expanded
	m.rebuildInlineBox(index)
	m.setContent()
	m.revealBlock()
}

// tailHint is the footer hint for the selected block's tail limit.
func (m Model) tailHint() string {
	if m.blockSel < 0 || !m.tailExpandable(m.blockSel) {
		return ""
	}
	if hidden := m.tailHidden(m.blockSel); hidden > 0 {
		return fmt.Sprintf("o show all (%d hidden)", hidden)
	}
	return "o collapse"
}
