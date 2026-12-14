package tui

import (
	"fmt"

	"github.com/michaelishri/exmd/internal/progress"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/theme"
)

// tickContrast is the contrast every tick keeps against what it sits on (3:1,
// the level asked of non-text indicators).
const tickContrast = 3.0

// tickPalette is the colors of the outline's ✓ on its three surfaces.
type tickPalette struct {
	// element and panel are the green on the focused and resting sidebar.
	element, panel theme.Color
	// selFg and selBg draw the tick on the selected row. selBg is the
	// selection's own color (Primary, the same background selRow paints
	// the rest of the row), so the tick blends into the highlighted row
	// instead of sitting on it as a separate cell. Green on Primary is
	// near-invisible in most themes, so the mark takes whichever text
	// color reads best on Primary instead.
	selFg, selBg theme.Color
}

// tickColors picks the tick's colors for a theme. The green is brought to
// tickContrast against each sidebar surface it sits on. On the selected
// row the tick shares the row's Primary background, and its mark is
// whichever of the theme's text colors reads best on Primary.
func tickColors(th theme.Theme) tickPalette {
	return tickPalette{
		element: theme.AdjustForSurface(th.Success, th.BackgroundElement, tickContrast),
		panel:   theme.AdjustForSurface(th.Success, th.BackgroundPanel, tickContrast),
		selFg:   theme.ReadableOn(th.Primary, th.Background, th.Bright, th.Text),
		selBg:   th.Primary,
	}
}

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
