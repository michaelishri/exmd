// Package render turns a parsed document into styled terminal lines.
//
// It is a pure function of (document, width, theme): the TUI re-renders on
// resize and the `exmd print` verb shares the same pipeline. Content is
// rendered with glamour, chunk by chunk, so the output carries the rendered
// line index of every heading (for outline navigation and scroll-spy) and
// every executable block (for badge placement and jumps).
package render

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/theme"
)

// HeadingMark is the rendered line at which a heading starts. Index i
// corresponds to Document.Headings[i].
type HeadingMark struct {
	Line   int    // 0-based rendered line index
	Number string // generated heading number ("1.1."), "" when none
}

// BlockMark is the rendered line at which an executable block's badge sits.
// Index i corresponds to Document.Blocks[i].
type BlockMark struct {
	Line     int // 0-based rendered line index
	End      int // exclusive rendered line after the block's last line
	Label    string
	BlockRef *doc.Block
	// Selected holds the block's code rows (Line+1 up to End) drawn on the
	// selected shade, for the block that holds the cursor. Nil without color.
	Selected []string
}

// Output is the rendered document.
type Output struct {
	Lines    []string // ANSI-styled, wrapped to width
	Headings []HeadingMark
	Blocks   []BlockMark
	Width    int
}

type boundary struct {
	line    int // 1-based source line where the chunk starts
	heading int // index into d.Headings, -1 otherwise
	block   int // index into d.Blocks, -1 otherwise
}

// Render renders d at the given width with the active theme. width <= 0
// falls back to DefaultWidth. The notty theme yields unstyled plain text.
func Render(d *doc.Document, width int, th theme.Theme) *Output {
	if width <= 0 {
		width = DefaultWidth
	}
	color := th.Name != theme.Notty.Name
	out := &Output{Width: width}
	numbers := headingNumbers(d)

	bounds := boundaries(d)
	srcLines := safeLines(strings.Split(string(d.Source), "\n"))

	var style, execStyle, selStyle ansi.StyleConfig
	if color {
		style = styleFor(th)
		execStyle = execStyleFor(th, th.ExecPanel)
		selStyle = execStyleFor(th, th.ExecSelected())
	} else {
		style = styles.ASCIIStyleConfig
	}
	canvas := backgroundEscape(th.Background)
	exec := backgroundEscape(th.ExecPanel)
	selected := backgroundEscape(th.ExecSelected())

	// Build the renderers once: glamour's setup is expensive and the same
	// two styles are used for every chunk in the document.
	renderer := newRenderer(style, width)
	execRenderer, selRenderer := renderer, renderer
	if color {
		execRenderer = newRenderer(execStyle, width)
		selRenderer = newRenderer(selStyle, width)
	}

	for i, b := range bounds {
		end := d.BodyLine + len(srcLines) // default: to EOF
		if i+1 < len(bounds) {
			end = bounds[i+1].line
		}
		if b.line > len(srcLines) {
			continue
		}
		chunk := joinLines(srcLines, b.line, end)
		if chunk == "" {
			continue
		}
		// One blank line between chunks, unless the previous chunk already
		// ends with a visually blank line (glamour pads heading blocks and
		// the executable surface now ends with a shaded blank row).
		if len(out.Lines) > 0 {
			if last := xansi.Strip(out.Lines[len(out.Lines)-1]); strings.TrimSpace(last) != "" {
				out.Lines = append(out.Lines, "")
			}
		}

		switch {
		case b.heading >= 0:
			number := numbers[b.heading]
			out.Headings = append(out.Headings, HeadingMark{
				Line:   len(out.Lines),
				Number: number,
			})
			out.appendGlamour(prefixHeadingNumber(chunk, number), renderer, canvas)
		case b.block >= 0:
			blk := d.Blocks[b.block]
			out.Blocks = append(out.Blocks, BlockMark{
				Line:     len(out.Lines),
				Label:    blockLabel(blk),
				BlockRef: blk,
			})
			mark := &out.Blocks[len(out.Blocks)-1]
			out.appendBadge(blk, th)
			start := len(out.Lines)
			out.appendGlamour(chunk, execRenderer, "")
			if color {
				paintExecLines(out.Lines[start:], width, canvas, exec)
				// Glamour's code block has a blank row above its first code
				// line; add a matching shaded blank row below the last one.
				out.Lines = append(out.Lines, shadedRow(width, canvas, exec))
				mark.Selected = selectedRows(chunk, selRenderer, width, canvas, selected, len(out.Lines)-start)
			}
			// The surface ends at the shaded blank row; the plain spacing
			// row below it belongs to the page, not to the block.
			mark.End = len(out.Lines)
			if color {
				out.Lines = append(out.Lines, "")
			}
		default:
			out.appendGlamour(chunk, renderer, canvas)
		}
	}

	return out
}

func shadedRow(width int, canvas, surface string) string {
	return canvas + " " + surface + strings.Repeat(" ", width-1) + "\x1b[0m"
}

// selectedRows renders a block's code rows again on the selected shade. It
// goes through the same steps as the normal rows so both have the same
// height; when they do not, the block simply shows no selected shade.
func selectedRows(chunk string, r *glamour.TermRenderer, width int, canvas, surface string, want int) []string {
	var tmp Output
	tmp.appendGlamour(chunk, r, "")
	paintExecLines(tmp.Lines, width, canvas, surface)
	tmp.Lines = append(tmp.Lines, shadedRow(width, canvas, surface))
	if len(tmp.Lines) != want {
		return nil
	}
	return tmp.Lines
}

// blockLabel is the single source of truth for an executable block's badge
// text and its render mark label.
func blockLabel(b *doc.Block) string {
	return termsafe.Visible(fmt.Sprintf("%s — line %d", b.Lang, b.Line))
}

// boundaries returns the chunk start lines: the first body line, then every
// heading and every executable-block fence, in document order. Every heading
// gets a chunk, so the outline has a mark for each. Each heading chunk ends
// right after the heading's last line — a synthetic boundary starts the
// section's content as its own chunk, which the separator blanks before, so
// every heading is followed by an empty line in the rendered output. A
// boundary after each block's closing fence keeps following prose out of the
// executable chunk.
func boundaries(d *doc.Document) []boundary {
	var bs []boundary
	used := map[int]bool{}
	add := func(b boundary) {
		bs = append(bs, b)
		used[b.line] = true
	}
	add(boundary{line: d.BodyLine, heading: -1, block: -1})
	for i, h := range d.Headings {
		end := max(h.EndLine, h.Line) // a setext heading includes its underline
		add(boundary{line: h.Line, heading: i, block: -1})
		add(boundary{line: end + 1, heading: -1, block: -1})
	}
	for i, b := range d.Blocks {
		add(boundary{line: b.Line, heading: -1, block: i})
	}
	// Without a boundary after the closing fence, prose following an
	// executable block joins its chunk and is painted with the executable
	// surface. Skip the boundary when a heading or another block already
	// starts on that line: it cuts the chunk at the same place and must
	// keep its own (higher priority) role.
	for _, b := range d.Blocks {
		line := b.EndLine + 1
		if !used[line] {
			add(boundary{line: line, heading: -1, block: -1})
		}
	}
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].line < bs[j].line })
	return bs
}

// joinLines joins 1-based source lines [start, end): `end` is the next
// boundary's line number, so the last included line is end-1.
func joinLines(srcLines []string, start, end int) string {
	if start < 1 {
		start = 1
	}
	last := end - 1
	if last > len(srcLines) {
		last = len(srcLines)
	}
	if start > last {
		return ""
	}
	var sb strings.Builder
	for i := start - 1; i < last; i++ {
		sb.WriteString(srcLines[i])
		sb.WriteByte('\n')
	}
	return dedent(sb.String())
}

// dedent removes a common leading-indentation prefix so that code blocks
// nested in list items render as top-level fences.
func dedent(chunk string) string {
	lines := strings.Split(chunk, "\n")
	minIndent := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := 0
		for n < len(l) && l[n] == ' ' {
			n++
		}
		if minIndent < 0 || n < minIndent {
			minIndent = n
		}
	}
	if minIndent <= 0 {
		return chunk
	}
	for i, l := range lines {
		if len(l) >= minIndent {
			lines[i] = l[minIndent:]
		}
	}
	return strings.Join(lines, "\n")
}
