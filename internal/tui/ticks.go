package tui

import (
	"fmt"

	"github.com/michaelishri/exmd/internal/progress"
	"github.com/michaelishri/exmd/internal/termsafe"
)

// toggleTick flips the tick on the outline entry the cursor is on. The
// cursor follows the reader's position in the document, so the key works
// from either pane. Ticks belong to headings: the title row and the blocks
// tab have nothing to tick.
func (m *Model) toggleTick() {
	if m.outline.tab != tabHeadings {
		m.flash = "ticks are for headings — press t for the headings tab"
		return
	}
	if m.outline.sel < 0 || m.outline.sel >= len(m.outline.entries) {
		m.flash = "nothing to tick here"
		return
	}
	e := m.outline.entries[m.outline.sel]
	if e.key == "" {
		m.flash = "nothing to tick here"
		return
	}
	on := m.ticks.Toggle(e.key)
	m.outline.entries[m.outline.sel].ticked = on
	if err := m.saveTicks(); err != nil {
		m.flash = "cannot save ticks: " + termsafe.Visible(err.Error())
		return
	}
	if on {
		m.flash = "ticked: " + e.label
		return
	}
	m.flash = "unticked: " + e.label
}

// clearTicks removes every tick in the document. The first X asks, the
// second clears; any other key withdraws it (see Model.handleKey).
func (m *Model) clearTicks() {
	n := m.ticks.Len()
	if n == 0 {
		m.flash = "no ticks to clear"
		return
	}
	if !m.clearArmed {
		m.clearArmed = true
		m.flash = fmt.Sprintf("press X again to clear %d tick(s)", n)
		return
	}
	m.clearArmed = false
	m.ticks = progress.Set{}
	for i := range m.outline.entries {
		m.outline.entries[i].ticked = false
	}
	if err := m.saveTicks(); err != nil {
		m.flash = "cannot save ticks: " + termsafe.Visible(err.Error())
		return
	}
	m.flash = "ticks cleared"
}

// saveTicks writes the ticks that still belong to a heading of the document.
func (m *Model) saveTicks() error {
	return progress.Save(m.doc.Path, m.ticks, progress.Keys(m.doc))
}
