package tui

import (
	"os"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/michaelishri/exmd/internal/theme"
)

// t is the theme new viewers start with; SetTheme changes it. A running
// viewer keeps its own theme and styles (Model.theme, Model.styles).
var t = theme.Dark

// styles are the lipgloss styles derived from one theme. OpenCode-adjacent
// visual language: no borders — separation comes from background shades —
// muted chrome, and color reserved for state.
type styles struct {
	row    lipgloss.Style
	selRow lipgloss.Style

	emptyState lipgloss.Style
	info       lipgloss.Style

	// sideTitle renders the sidebar's title row — the document's
	// first h1: bright bold text on the panel background.
	sideTitle lipgloss.Style

	// The sidebar's resting shades: the same surfaces on the muted panel
	// background, used while the sidebar does not hold focus. Focus lifts
	// the strip to the full panel color.
	rowMuted        lipgloss.Style
	rowHiMuted      lipgloss.Style
	sideTitleMuted  lipgloss.Style
	emptyStateMuted lipgloss.Style

	// rowHi shades top-level heading rows (h1/h2) with bright text;
	// deeper heading levels use row's muted text.
	rowHi lipgloss.Style

	// gutterBar colors the selection rail at the left edge of the
	// text area; the three state styles color it while a block executes.
	gutterBar lipgloss.Style
	railRun   lipgloss.Style
	railDone  lipgloss.Style
	railFail  lipgloss.Style

	// The status markers shown at the end of an executed block's label:
	// a spinner while it runs, ✓ when it succeeded, ✗ when it failed.
	markRun  lipgloss.Style
	markDone lipgloss.Style
	markFail lipgloss.Style
	markNote lipgloss.Style // the "· stale" note

	// The outline's ✓ on the sidebar's three surfaces: the raised element
	// shade while focused, the resting panel shade, and the selected row,
	// where it shares the row's Primary background (see tickColors).
	tick      lipgloss.Style
	tickMuted lipgloss.Style
	tickSel   lipgloss.Style

	// footerBar is the left pane's footer band (derived surface, readable
	// foreground), and sideFooterBand the settings sidebar's. Both depend
	// only on the theme, so they are derived once in newStyles instead of
	// on every frame.
	footerBar      lipgloss.Style
	sideFooterBand lipgloss.Style

	// execEdge is the separator under an executable code block: muted
	// foreground on the exec shade.
	execEdge lipgloss.Style
	// execEdgeSelected is the same separator under the selected block. The
	// selected shade sits closer to the separator's tone, so the line is
	// brought to 3:1 against it to stay easy to see.
	execEdgeSelected lipgloss.Style
}

// SetTheme sets the theme new viewers start with. Call it before New.
func SetTheme(th theme.Theme) {
	t = th
}

// startProfile is the color profile new viewers assume until Bubble Tea
// reports the terminal's own (tea.ColorProfileMsg).
var startProfile = colorprofile.Detect(os.Stdout, os.Environ())

// SetColorProfile sets the color profile new viewers start with.
func SetColorProfile(p colorprofile.Profile) {
	startProfile = p
}

// newStyles derives every style from th.
// edgeContrast is the contrast the separator under the selected block keeps
// against the selected shade (3:1, the level asked of non-text indicators).
const edgeContrast = 3.0

func newStyles(th theme.Theme) styles {
	var s styles
	// Focused sidebar rows sit on the raised shade; the resting strip uses
	// the darker panel shade so it is visible for its full height.
	s.row = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.TextMuted))).
		Background(lipgloss.Color(string(th.BackgroundElement)))

	// The selected row inverts into the primary (state) color: the
	// background carries the selection, and bold keeps it visible in the
	// notty theme where color is unavailable.
	s.selRow = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Background))).
		Background(lipgloss.Color(string(th.Primary))).
		Bold(true)

	s.emptyState = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.TextMuted))).
		Background(lipgloss.Color(string(th.BackgroundElement)))

	s.info = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.TextMuted)))

	s.sideTitle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Text))).
		Background(lipgloss.Color(string(th.BackgroundElement))).
		Bold(true)

	s.rowHi = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Text))).
		Background(lipgloss.Color(string(th.BackgroundElement)))

	// The sidebar's resting strip is painted on the panel shade for its
	// full height. Focus lifts it to the raised element shade; text colors
	// stay the same in both states.
	s.rowMuted = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.TextMuted))).
		Background(lipgloss.Color(string(th.BackgroundPanel)))
	s.rowHiMuted = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Text))).
		Background(lipgloss.Color(string(th.BackgroundPanel)))
	s.sideTitleMuted = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Text))).
		Background(lipgloss.Color(string(th.BackgroundPanel))).
		Bold(true)
	s.emptyStateMuted = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.TextMuted))).
		Background(lipgloss.Color(string(th.BackgroundPanel)))

	s.gutterBar = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Primary)))
	s.railRun = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Running)))
	s.railDone = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Success)))
	s.railFail = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Error)))

	s.markRun = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.Running)))
	s.markDone = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.Success)))
	s.markFail = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.Error)))
	s.markNote = lipgloss.NewStyle().Foreground(lipgloss.Color(string(th.Warning)))

	tc := tickColors(th)
	s.tick = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(tc.element))).
		Background(lipgloss.Color(string(th.BackgroundElement)))
	s.tickMuted = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(tc.panel))).
		Background(lipgloss.Color(string(th.BackgroundPanel)))
	s.tickSel = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(tc.selFg))).
		Background(lipgloss.Color(string(tc.selBg))).
		Bold(true)

	// The exec block's output separator uses the same chrome tone as the
	// footer hairline.
	s.execEdge = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(th.Separator))).
		Background(lipgloss.Color(string(th.ExecPanel)))
	s.execEdgeSelected = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(theme.AdjustForSurface(th.Separator, th.ExecSelected(), edgeContrast)))).
		Background(lipgloss.Color(string(th.ExecSelected())))

	// The footer bands sit a few shades above their panels. The foreground
	// is chosen by measured contrast: TextMuted is too dim against the
	// derived surface in several themes.
	footerBg := theme.Lift(th.BackgroundElement, 0.12)
	s.footerBar = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(footerForeground(th, footerBg)))).
		Background(lipgloss.Color(string(footerBg)))
	bandBg := theme.Lift(th.BackgroundPanel, 0.10)
	s.sideFooterBand = lipgloss.NewStyle().
		Foreground(lipgloss.Color(string(footerForeground(th, bandBg)))).
		Background(lipgloss.Color(string(bandBg)))
	return s
}
