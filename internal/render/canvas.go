package render

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/theme"
)

// backgroundEscape converts a theme color into a true-color background SGR,
// the same encoding lipgloss emits for the token in the chrome. The output
// layer (Bubble Tea, or the CLI's color-profile writer) reduces it for
// terminals with fewer colors. An empty or invalid token yields no escape,
// which is how "notty" renders plain text.
func backgroundEscape(c theme.Color) string {
	if c == "" {
		return ""
	}
	r, g, b, a := lipgloss.Color(string(c)).RGBA()
	if a == 0 {
		return ""
	}
	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
}

// PaintCanvas paints the entire view with the theme's canvas background.
// Every written cell gets an explicit background: relying on the terminal's
// own would mix the theme with the terminal palette on light backgrounds.
//
// A reset inside a line is followed by the canvas again, unless the next
// escape explicitly sets a surface of its own (an executable block or an
// inline code span). That keeps each surface confined to the cells it was
// drawn on instead of bleeding to the end of the row.
func PaintCanvas(view string, width int, th theme.Theme) string {
	if th.Name == theme.Notty.Name {
		return view
	}
	canvas := backgroundEscape(th.Background)
	if canvas == "" {
		return view
	}
	lines := strings.Split(view, "\n")
	for i, line := range lines {
		lines[i] = paintLine(line, width, canvas)
	}
	return strings.Join(lines, "\n")
}

// paintLine paints one line. The SGR sequences are found by scanning for
// ESC rather than by matching a regexp over the whole line: a frame can
// carry hundreds of sequences, and each match used to allocate index pairs
// and split parameter strings. Inserting the canvas escape never changes
// the visible width, so the padding is measured on the input line instead
// of on the (larger) built one.
func paintLine(line string, width int, canvas string) string {
	visible := ansi.StringWidth(line)

	var sb strings.Builder
	sb.Grow(len(line) + len(canvas) + 16)
	sb.WriteString(canvas)

	last := 0
	for i := 0; i < len(line); {
		rel := strings.IndexByte(line[i:], '\x1b')
		if rel < 0 {
			break
		}
		start := i + rel
		params, end, ok := sgrParamsAt(line, start)
		if !ok {
			i = start + 1
			continue
		}
		sb.WriteString(line[last:start])
		sb.WriteString(line[start:end])
		if isResetParams(params) && !nextSetsBackground(line, end) {
			sb.WriteString(canvas)
		}
		last = end
		i = end
	}
	sb.WriteString(line[last:])

	if visible < width {
		sb.WriteString(strings.Repeat(" ", width-visible))
	}
	sb.WriteString("\x1b[0m")
	return sb.String()
}

// sgrParamsAt reads the SGR sequence starting at start (line[start] is ESC).
// It returns the parameter text between ESC[ and the final m, and the index
// just past the m. ok is false when no SGR sequence starts there.
func sgrParamsAt(line string, start int) (params string, end int, ok bool) {
	if start+1 >= len(line) || line[start+1] != '[' {
		return "", 0, false
	}
	i := start + 2
	for i < len(line) && (line[i] == ';' || ('0' <= line[i] && line[i] <= '9')) {
		i++
	}
	if i >= len(line) || line[i] != 'm' {
		return "", 0, false
	}
	return line[start+2 : i], i + 1, true
}

// nextSetsBackground reports whether an SGR sequence immediately after pos
// (the index just past the previous sequence) sets a background. Such an
// escape is the producer re-establishing its own surface; adding the canvas
// here would overwrite it.
func nextSetsBackground(line string, pos int) bool {
	if pos >= len(line) || line[pos] != '\x1b' {
		return false
	}
	params, _, ok := sgrParamsAt(line, pos)
	return ok && setsBackground(params)
}

func isResetParams(params string) bool {
	// Only a leading reset counts. A `0` later in a sequence is usually a
	// zero color channel (e.g. 38;2;123;93;0), not a reset. Leading and
	// trailing separators carry no parameter, matching the old split:
	// "" and "0" (after trimming ';') are resets.
	params = strings.Trim(params, ";")
	return params == "" || params == "0" || strings.HasPrefix(params, "0;")
}

func setsBackground(params string) bool {
	for {
		tok, rest, found := strings.Cut(params, ";")
		switch tok {
		case "40", "41", "42", "43", "44", "45", "46", "47", "48":
			return true
		}
		if !found {
			return false
		}
		params = rest
	}
}
