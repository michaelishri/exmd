package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/progress"
	"github.com/michaelishri/exmd/internal/render"
	"github.com/michaelishri/exmd/internal/termsafe"
)

const (
	tabHeadings = 0
	tabBlocks   = 1
)

// outlineEntry is one navigable row of the sidebar.
type outlineEntry struct {
	label      string
	level      int // heading level for indentation (headings tab)
	renderLine int // 0-based rendered line to jump to
	// key identifies a heading across edits, so its tick follows it; it is
	// empty on the blocks tab, which carries no ticks.
	key string
	// ticked shows the reader's ✓ on the headings tab.
	ticked bool
}

// outlineModel is the right-hand sidebar: document outline (headings) or
// executable blocks, with a single unified cursor that mirrors the content
// scroll position.
type outlineModel struct {
	tab     int
	title   string // the document's first h1
	sel     int
	visible bool
	width   int
	entries []outlineEntry

	// keys caches the headings' tick identities for keysDoc: hashing
	// every heading on every relayout (each theme-preview keypress)
	// was pure waste — keys depend only on the document's headings.
	keysDoc *doc.Document
	keys    []string
}

func newOutline() outlineModel {
	return outlineModel{tab: tabHeadings}
}

// sidebarTitle returns the title row's text and the index of the first h1,
// which stays out of the outline entries. A frontmatter title wins; the h1
// is the fallback, then the document title (file name) when there is no h1.
func sidebarTitle(d *doc.Document) (string, int) {
	firstH1 := -1
	for i, h := range d.Headings {
		if h.Level == 1 {
			firstH1 = i
			break
		}
	}
	if d.Title != "" {
		return d.Title, firstH1
	}
	if firstH1 >= 0 {
		return d.Headings[firstH1].Text, firstH1
	}
	return d.HeadingText(), -1
}

// rebuild recomputes entries from the current render and tab. ticks is the
// reader's set of ticked headings.
func (o *outlineModel) rebuild(d *doc.Document, out *render.Output, width int, ticks progress.Set) {
	o.width = width
	title, skip := sidebarTitle(d)
	o.title = termsafe.Visible(title)
	o.entries = o.entries[:0]
	switch o.tab {
	case tabHeadings:
		if o.keysDoc != d {
			o.keys = progress.Keys(d)
			o.keysDoc = d
		}
		keys := o.keys
		// The first h1 is the title row, not a selectable entry.
		for i, h := range d.Headings {
			if i == skip {
				continue
			}
			if i >= len(out.Headings) {
				break
			}
			label := termsafe.Visible(h.Text)
			if n := out.Headings[i].Number; n != "" {
				label = n + " " + label
			}
			if strings.TrimSpace(label) == "" {
				label = "(untitled)"
			}
			e := outlineEntry{
				label:      label,
				level:      h.Level,
				renderLine: out.Headings[i].Line,
			}
			if i < len(keys) {
				e.key = keys[i]
				e.ticked = ticks.Has(keys[i])
			}
			o.entries = append(o.entries, e)
		}
	case tabBlocks:
		for i, bm := range out.Blocks {
			if i >= len(d.Blocks) {
				break
			}
			o.entries = append(o.entries, outlineEntry{
				label:      bm.Label,
				renderLine: bm.Line,
			})
		}
	}
	if o.sel >= len(o.entries) {
		o.sel = len(o.entries) - 1
	}
}

// move shifts the cursor and reports whether anything changed. Index -1 is
// the title row: it sits above the first outlineEntry and takes the reader to the
// very top of the document, so moving up from the first outlineEntry lands there.
func (o *outlineModel) move(delta int) bool {
	if len(o.entries) == 0 {
		return false
	}
	n := o.sel + delta
	if n < -1 {
		n = -1
	}
	if n >= len(o.entries) {
		n = len(o.entries) - 1
	}
	if n == o.sel {
		return false
	}
	o.sel = n
	return true
}

// first selects the title row, the very top of the outline.
func (o *outlineModel) first() bool {
	if o.sel == -1 {
		return false
	}
	o.sel = -1
	return true
}

func (o *outlineModel) last() bool {
	if len(o.entries) == 0 || o.sel == len(o.entries)-1 {
		return false
	}
	o.sel = len(o.entries) - 1
	return true
}

// Sidebar geometry: one base column of left padding at the top level
// (deeper heading levels indent from there), and one blank pad row at the
// top and bottom of the strip.
const panePad = 1

// gutterCols are the columns at the left edge of every heading row that hold
// the tick: a blank, the ✓ or a blank, and a blank before the label. They
// are reserved whether or not a row is ticked, so ticking moves nothing, and
// they sit beside the label so the tick reads as part of its row.
const gutterCols = 3

// view renders the sidebar as a full-height shaded column: a blank pad row,
// the document's title (two columns in), a blank pad row, then the packed
// entries, with blank rows padding the bottom. The layout is identical
// whether or not the sidebar holds focus — focus is expressed by shading
// alone. While the sidebar does not hold focus the strip rests on the panel
// shade; focus lifts it to the raised element shade.
func (o *outlineModel) view(height int, focused bool, st styles) string {
	if !o.visible {
		return ""
	}
	rows := make([]string, height)

	// The strip's surfaces: the resting (muted) shades while unfocused,
	// the full panel shades while focused. Selected rows always render on
	// the primary background.
	resting, bright := st.row, st.rowHi
	titleBg, emptyBg := st.sideTitle, st.emptyState
	if !focused {
		resting, bright = st.rowMuted, st.rowHiMuted
		titleBg, emptyBg = st.sideTitleMuted, st.emptyStateMuted
	}

	// The whole column is painted; the bottom row stays blank. Every
	// blank row is the same string, rendered once per frame.
	blankRow := resting.Width(o.width).Render("")
	for r := range rows {
		rows[r] = blankRow
	}
	setRow := func(r int, s string) {
		if 0 <= r && r < height {
			rows[r] = s
		}
	}

	// Title row: the document's title, two columns in. It doubles as
	// the topmost selectable row (sel == -1): when the cursor is on it,
	// it carries the selection background like any other row, and the
	// content scrolls to the very top.
	const titleRow = 1
	const titlePad = 2
	titleText := strings.Repeat(" ", titlePad) + ansi.Truncate(o.title, o.width-titlePad-1, "…")
	if o.sel < 0 {
		setRow(titleRow, st.selRow.Width(o.width).Render(titleText))
	} else {
		setRow(titleRow, titleBg.Width(o.width).Render(titleText))
	}

	top := 3 // top pad + title + pad
	bottomPad := 1
	visible := height - top - bottomPad
	if visible < 1 {
		visible = 1
	}
	start := 0
	if len(o.entries) > visible {
		start = o.sel - visible/2
		if start < 0 {
			start = 0
		}
		if start+visible > len(o.entries) {
			start = len(o.entries) - visible
		}
	}

	if len(o.entries) == 0 {
		empty := "no headings"
		if o.tab == tabBlocks {
			empty = "no blocks"
		}
		setRow(top, emptyBg.Width(o.width).Render(strings.Repeat(" ", panePad)+empty))
		return strings.Join(rows, "\n")
	}
	pad := strings.Repeat(" ", panePad)
	for r := 0; r < visible; r++ {
		row := top + r
		if row >= height-bottomPad {
			break
		}
		idx := start + r
		if idx >= len(o.entries) {
			break
		}
		e := o.entries[idx]
		mark := " "
		if e.ticked {
			mark = "✓"
		}
		indent := ""
		if o.tab == tabHeadings {
			n := e.level - 1
			if n > 3 {
				n = 3
			}
			if n < 0 {
				n = 0
			}
			indent = strings.Repeat("  ", n)
		}
		label := indent + e.label
		// The selection is carried entirely by the row's background: the
		// text keeps its column, so nothing shifts when the cursor moves.
		// The tick has its own gutter before the label, so a tick never
		// shifts a label either.
		text := ansi.Truncate(label, o.width-gutterCols-1, "…")
		if idx == o.sel {
			setRow(row, st.selRow.Render(pad)+st.tickSel.Render(mark)+
				st.selRow.Width(o.width-panePad-1).Render(" "+text))
			continue
		}
		// h1/h2 rows read bright; deeper heading levels stay muted.
		rowBg, tick := resting, st.tick
		if !focused {
			tick = st.tickMuted
		}
		if o.tab == tabHeadings && e.level <= 2 {
			rowBg = bright
		}
		setRow(row, rowBg.Render(pad)+tick.Render(mark)+
			rowBg.Width(o.width-panePad-1).Render(" "+text))
	}
	return strings.Join(rows, "\n")
}
