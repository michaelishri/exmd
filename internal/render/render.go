// Package render turns a parsed document into styled terminal lines.
//
// It is a pure function of (document, width, theme): the TUI re-renders on
// resize and the `exmd print` verb shares the same pipeline. Content is
// rendered with glamour, chunk by chunk, so the output carries the rendered
// line index of every heading (for outline navigation and scroll-spy) and
// every executable block (for badge placement and jumps).
package render

import (
	"bytes"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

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

	var style, execStyle ansi.StyleConfig
	if color {
		style = styleFor(th)
		execStyle = execStyleFor(th, th.ExecPanel)
	} else {
		style = styles.ASCIIStyleConfig
	}
	canvas := backgroundEscape(th.Background)
	exec := backgroundEscape(th.ExecPanel)

	// Split the document into independent chunks first, render them (in
	// parallel when there are enough to be worth it — glamour is the
	// whole cost of Render and chunks do not interact), then assemble
	// the output in document order. Assembly is where heading/block
	// marks and the blank separator between chunks are decided, so the
	// parallel path produces exactly the sequential output.
	jobs := make([]chunkJob, 0, len(bounds))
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
		job := chunkJob{kind: jobProse, text: chunk}
		switch {
		case b.heading >= 0:
			job.kind, job.index = jobHeading, b.heading
			job.text = prefixHeadingNumber(chunk, numbers[b.heading])
		case b.block >= 0:
			job.kind, job.index = jobBlock, b.block
		}
		jobs = append(jobs, job)
	}

	rendered := renderChunks(jobs, style, execStyle, color, width, canvas, exec)

	for ji, job := range jobs {
		// One blank line between chunks, unless the previous chunk already
		// ends with a visually blank line (glamour pads heading blocks and
		// the executable surface now ends with a shaded blank row).
		if len(out.Lines) > 0 {
			if last := xansi.Strip(out.Lines[len(out.Lines)-1]); strings.TrimSpace(last) != "" {
				out.Lines = append(out.Lines, "")
			}
		}

		switch job.kind {
		case jobHeading:
			out.Headings = append(out.Headings, HeadingMark{
				Line:   len(out.Lines),
				Number: numbers[job.index],
			})
			out.Lines = append(out.Lines, rendered[ji]...)
		case jobBlock:
			blk := d.Blocks[job.index]
			out.Blocks = append(out.Blocks, BlockMark{
				Line:     len(out.Lines),
				Label:    blockLabel(blk),
				BlockRef: blk,
			})
			out.appendBadge(blk, th)
			out.Lines = append(out.Lines, rendered[ji]...)
			// The surface ends at the shaded blank row; the plain spacing
			// row below it belongs to the page, not to the block.
			out.Blocks[len(out.Blocks)-1].End = len(out.Lines)
			if color {
				out.Lines = append(out.Lines, "")
			}
		default:
			out.Lines = append(out.Lines, rendered[ji]...)
		}
	}

	return out
}

// chunkKind distinguishes the three roles a render chunk can play.
type chunkKind int

const (
	jobProse chunkKind = iota
	jobHeading
	jobBlock
)

// chunkJob is one independently renderable piece of the document. index
// is the heading or block index for those kinds, -1 for prose.
type chunkJob struct {
	kind  chunkKind
	index int
	text  string
}

// parallelMinChunks is the job count above which chunks render on worker
// goroutines. Below it, goroutine and renderer-per-worker setup costs
// more than it saves. A var so tests can force each path.
var parallelMinChunks = 32

// renderChunks renders every job to its styled lines. Each worker owns
// its glamour renderers (a TermRenderer is not safe for concurrent use);
// styles are built and chroma styles registered by the caller before any
// worker starts, so workers only read shared configuration.
func renderChunks(jobs []chunkJob, style, execStyle ansi.StyleConfig, color bool, width int, canvas, exec string) [][]string {
	results := make([][]string, len(jobs))
	workers := 1
	if len(jobs) >= parallelMinChunks {
		workers = min(runtime.GOMAXPROCS(0), len(jobs))
	}
	if workers <= 1 {
		plain := newRenderer(style, width)
		execRenderer := plain
		if color {
			execRenderer = newRenderer(execStyle, width)
		}
		for i, job := range jobs {
			results[i] = renderChunk(job, plain, execRenderer, color, width, canvas, exec)
		}
		return results
	}

	var next atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			plain := newRenderer(style, width)
			execRenderer := plain
			if color {
				execRenderer = newRenderer(execStyle, width)
			}
			for {
				i := int(next.Add(1) - 1)
				if i >= len(jobs) {
					return
				}
				results[i] = renderChunk(jobs[i], plain, execRenderer, color, width, canvas, exec)
			}
		}()
	}
	wg.Wait()
	return results
}

// renderChunk renders one job to its lines, painting the executable
// surface for block chunks (including the shaded blank row glamour adds
// above the first code line, mirrored below the last one).
func renderChunk(job chunkJob, plain, execRenderer *glamour.TermRenderer, color bool, width int, canvas, exec string) []string {
	var tmp Output
	if job.kind == jobBlock {
		tmp.appendGlamour(job.text, execRenderer, "")
		if color {
			paintExecLines(tmp.Lines, width, canvas, exec)
			tmp.Lines = append(tmp.Lines, shadedRow(width, canvas, exec))
		}
		return tmp.Lines
	}
	tmp.appendGlamour(job.text, plain, canvas)
	return tmp.Lines
}

func shadedRow(width int, canvas, surface string) string {
	return canvas + " " + surface + strings.Repeat(" ", width-1) + "\x1b[0m"
}

// SelectedRows renders one executable block's code rows (its fence lines
// through the closing fence, plus the shaded blank row) on the selected
// shade. It goes through the same steps as the normal rows so both have
// the same height; callers compare the length with the block's row count
// and show no selected shade when they differ. Rendering is lazy — only
// the block holding the cursor needs these rows — so Render does not pay
// a second glamour pass for every block in the document. Nil for the
// notty theme and for out-of-range blocks.
func SelectedRows(d *doc.Document, b *doc.Block, width int, th theme.Theme) []string {
	if th.Name == theme.Notty.Name || b == nil {
		return nil
	}
	if width <= 0 {
		width = DefaultWidth
	}
	srcLines := bytes.Split(d.Source, []byte("\n"))
	lo := b.Line - 1
	if lo < 0 || lo >= len(srcLines) {
		return nil
	}
	hi := min(b.EndLine, len(srcLines))
	var sb strings.Builder
	for i := lo; i < hi; i++ {
		sb.WriteString(termsafe.Visible(string(srcLines[i])))
		sb.WriteByte('\n')
	}
	chunk := dedent(sb.String())
	if chunk == "" {
		return nil
	}
	canvas := backgroundEscape(th.Background)
	surface := backgroundEscape(th.ExecSelected())
	r := newRenderer(execStyleFor(th, th.ExecSelected()), width)
	var tmp Output
	tmp.appendGlamour(chunk, r, "")
	paintExecLines(tmp.Lines, width, canvas, surface)
	tmp.Lines = append(tmp.Lines, shadedRow(width, canvas, surface))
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
