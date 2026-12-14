// Package tui implements the exmd viewer: the rendered document on the
// left, the document outline as a shaded 50-column sidebar on the right,
// and a footer with context-aware shortcuts and the file path. The visual
// language follows the OpenCode TUI — borderless, separated by background
// shades, color reserved for state. Executable blocks run in place, with
// their output streaming into the document beneath them.
package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/progress"
	"github.com/michaelishri/exmd/internal/render"
	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/termsafe"
	"github.com/michaelishri/exmd/internal/theme"
)

const (
	minSidebarWidth = 90
	sidebarCols     = 50
	gutterWidth     = 2
	railWidth       = 1
	minViewWidth    = 20
	minViewHeight   = 4
	footerRows      = 3 // blank pad, footer row, blank row below
	paneInsets      = 2
	minContentWidth = 10
)

type focusArea int

const (
	focusContent focusArea = iota
	focusOutline
)

// Model is the bubbletea model of the viewer.
type Model struct {
	doc *doc.Document

	width, height int
	laidOut       bool

	out     *render.Output
	content viewport.Model
	outline outlineModel
	focus   focusArea

	// Cached row strings. Built on resize, reused on every View.
	blankRow, gutterRow string
	shifts              []int // inserted box lines per rendered line

	// raw caches the document lines with inline output boxes spliced in,
	// rebuilt by setContent. Mouse selection only repaints from it.
	raw []string

	// sets are the --set values given at launch.
	sets              map[string]string
	theme             theme.Theme
	styles            styles               // derived from theme
	profile           colorprofile.Profile // what the terminal can display
	wrapOutput        bool                 // wrap long output lines instead of scrolling them
	allowParallelRuns bool                 // several blocks may run at the same time

	// hostEnv is the host environment blocks run with; nil means the process
	// environment.
	hostEnv []string
	// envReport describes the .env file read at startup, for the settings
	// Environment page.
	envReport EnvReport

	// statePath is the state file of this run; empty when there is none.
	// vars are the variables blocks run with and known is what the state
	// file held when we last read or wrote it, so only a block's own changes
	// are written back. track follows where each value came from.
	statePath string
	vars      map[string]string
	known     map[string]string
	track     varsTrack

	// blockSel is the executable block highlighted in the text area
	// (index into the document's blocks); -1 when block selection is off.
	blockSel int

	// selRowsCache memoises the selected block's code rows on the selected
	// shade (see render.SelectedRows): rendering them is a second glamour
	// pass over the block, paid once per (document, block, width, theme)
	// instead of on every content rebuild. A pointer so value copies of
	// the model share it.
	selRowsCache *selRowsCache

	// paintMemo memoises the last canvas-painted frame: Bubble Tea calls
	// View after messages that change nothing (mouse motion outside a
	// drag, key releases), and repainting the identical body is pure
	// waste. A pointer so value copies share it.
	paintMemo *paintMemo

	// outDoc/outWidth/outTheme identify the render in out, so relayout
	// can skip the glamour pass when nothing it depends on changed
	// (duplicate resize messages, profile reports that do not change
	// the effective theme, settings open/close at the same geometry).
	outDoc   *doc.Document
	outWidth int
	outTheme string

	// inline keeps a persistent output box and status per executed block.
	inline map[int]*inlineState

	// Each run owns an exec.Session kept on its inlineState, so several
	// runs can be in flight at once without sharing one session.

	// snap is the snapshot continuously saved for this document. When a
	// session was resumed, restoredNext starts the first run's session
	// at the saved block cursor.
	snap         *session.Snapshot
	restoredNext int
	resuming     bool
	lastSave     time.Time

	// saveEnabled turns session saving off (--no-session). sessionStarted
	// becomes true once there is something worth saving — a resumed
	// session or a first run — so merely opening and quitting a document
	// never replaces the session saved for it.
	saveEnabled    bool
	sessionStarted bool
	saved          bool
	// sessWriter writes throttled snapshots off the Update goroutine;
	// see sessionWriter. A pointer so value copies of the model share
	// the one writer (starting it twice would split the queue).
	sessWriter *sessionWriter

	// blockKeys maps document block indices to stable content identities.
	blockKeys []string

	// spin is the spinner frame; spinning is true while ticks are scheduled.
	spin     int
	spinning bool

	// paneHeight is the height of the body panes (rail, gutter, sidebar,
	// content block including its padding rows); the viewport itself shows
	// paneHeight minus the content's two padding rows.
	paneHeight int

	// flash is a short-lived reaction shown in the footer, e.g. after a
	// copy. The next key press clears it.
	flash string

	// sel is the active mouse text selection in the content pane.
	sel textSelection

	// settings holds the settings panel state when it is open.
	settings settingsModel

	// prompt asks whether to restore the session saved for this document
	// and state file. It is open from the first frame until answered.
	prompt resumePrompt

	// ticks are the headings the reader has ticked off, keyed so a tick
	// follows its heading across edits. clearArmed waits for the second X
	// that clears them all.
	ticks      progress.Set
	clearArmed bool
}

// New builds the model for a loaded document; sets are the --set values given
// at launch. They are variables of the run even without a state file.
func New(res *doc.Result, sets map[string]string) Model {
	m := Model{
		doc:          res.Doc,
		content:      viewport.New(),
		outline:      newOutline(),
		focus:        focusContent,
		sets:         sets,
		vars:         cloneStringMap(sets),
		theme:        t,
		styles:       newStyles(t),
		profile:      startProfile,
		blockSel:     -1,
		selRowsCache: &selRowsCache{block: -1},
		paintMemo:    &paintMemo{},
		inline:       map[int]*inlineState{},
		track:        initialTrack(sets, sets),

		saveEnabled: true,
		sessWriter:  newSessionWriter(),
	}
	m.content.MouseWheelEnabled = true
	if cfg, err := config.Load(); err == nil {
		m.wrapOutput = cfg.WrapOutputEnabled()
		m.allowParallelRuns = cfg.ParallelRunsEnabled()
	}
	// The document is laid out to the pane width; there is nothing to scroll
	// sideways, so left/right (and h/l) must not shift it.
	m.content.SetHorizontalStep(0)
	m.content.KeyMap.Left.SetEnabled(false)
	m.content.KeyMap.Right.SetEnabled(false)
	if s, err := session.New(res.Doc, ""); err == nil {
		m.snap = s
		m.blockKeys = append([]string(nil), s.Keys...)
	}
	// Ticks belong to the document, not to the run: a file that cannot be
	// read is reported in the footer and the viewer starts with none.
	ticks, err := progress.Load(res.Doc.Path)
	if err != nil {
		m.flash = "cannot read ticks: " + termsafe.Visible(err.Error())
	}
	m.ticks = ticks
	return m
}

// NewWithSnapshot builds the model with a saved session already restored.
// Execution state, per-block output, and the selected block come back; the
// live process, host environment, and view position do not. The launcher
// asks first (see Model.WithResumePrompt); this is the answered form.
func NewWithSnapshot(res *doc.Result, sets map[string]string, snap *session.Snapshot) Model {
	m := New(res, sets)
	if snap != nil {
		m.resumeFrom(snap)
	}
	return m
}

// resumeFrom makes a saved snapshot the viewer's state: the cursor, the
// inline boxes, the block the next engine session starts at, and the
// snapshot that will be saved from here on.
func (m *Model) resumeFrom(snap *session.Snapshot) {
	plan, err := snap.Plan(m.doc)
	if err != nil {
		m.flash = "cannot resume: " + err.Error()
		return
	}
	m.snap = snap
	m.blockKeys = append([]string(nil), snap.Keys...)
	if len(m.blockKeys) != len(m.doc.Blocks) {
		m.blockKeys = session.BlockKeys(m.doc)
	}
	// Keep saving under this run's state file even when the snapshot was
	// written under another spelling of the same path.
	if m.statePath != "" {
		if abs, err := filepath.Abs(m.statePath); err == nil {
			m.snap.StatePath = abs
		}
	}
	m.sessionStarted = true
	interrupted := m.adoptPlan(plan)
	// Notices from the launch (the state file, .env) stay readable beside
	// the summary.
	m.leadNotice(resumeSummary(len(plan.Changed), len(plan.Stale), interrupted))
}

// adoptPlan makes a restore plan the viewer's state: the cursor, the inline
// boxes, the block the next engine session starts at, and the snapshot that
// will be saved. It returns the number of interrupted runs.
func (m *Model) adoptPlan(plan *session.RestorePlan) int {
	m.resuming = true
	m.restoredNext = plan.Next
	m.blockSel = plan.BlockSel
	interrupted := applyRestore(m, plan)

	m.snap.Keys = append([]string(nil), m.blockKeys...)
	m.snap.BlockSel = m.blockSel
	m.snap.BlockSelKey = ""
	if m.blockSel >= 0 && m.blockSel < len(m.blockKeys) {
		m.snap.BlockSelKey = m.blockKeys[m.blockSel]
	}
	m.snap.Next = plan.Next
	return interrupted
}

// applyRestore folds a restore plan into the model's inline boxes. It returns
// the number of saved runs that were interrupted when the snapshot was written.
func applyRestore(m *Model, plan *session.RestorePlan) int {
	interrupted := 0
	for index, br := range plan.Blocks {
		st := m.stateFor(index)
		st.lines = append([]string(nil), br.Lines...)
		st.dropped = br.Dropped
		st.urlsValid = false
		st.status = br.Status
		st.done = br.Done
		st.active = false
		st.stale = br.Stale
		if br.Active {
			interrupted++
			st.done = true
		}
		if br.Err != "" {
			st.err = errors.New(br.Err)
		}
	}
	return interrupted
}

func resumeSummary(changed, stale, interrupted int) string {
	parts := []string{"session resumed"}
	if changed > 0 {
		parts = append(parts, fmt.Sprintf("%d changed block(s)", changed))
	}
	if stale > 0 {
		parts = append(parts, fmt.Sprintf("%d stale output(s)", stale))
	}
	if interrupted > 0 {
		parts = append(parts, fmt.Sprintf("%d interrupted run(s) marked stopped", interrupted))
	}
	return strings.Join(parts, " — ")
}

// WithoutSessionSaving returns the model with session saving turned off: the
// viewer works as usual but never writes a snapshot.
func (m Model) WithoutSessionSaving() Model {
	m.saveEnabled = false
	return m
}

// WithHostEnv returns the model with the environment its blocks inherit.
// The launcher passes the process environment with a .env file merged under
// it; nil keeps the plain process environment.
func (m Model) WithHostEnv(env []string) Model {
	m.hostEnv = env
	return m
}

// WithNotice returns the model with a message shown in the footer until the
// first key press.
func (m Model) WithNotice(text string) Model {
	m.flash = text
	return m
}

// AddNotice is WithNotice that keeps any message already showing, joining
// the two with a dash.
func (m Model) AddNotice(text string) Model {
	if m.flash != "" {
		text = m.flash + " — " + text
	}
	m.flash = text
	return m
}

// SessionSaved reports whether the viewer wrote a session snapshot.
func (m Model) SessionSaved() bool { return m.saved }

func cloneStringMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		if m.laidOut && msg.Width == m.width && msg.Height == m.height {
			return m, nil // duplicate report: nothing to relayout
		}
		m.resize(msg.Width, msg.Height)
		return m, nil

	case inlineEventMsg:
		m.applyInlineEvents(msg.index, msg.evs)
		if m.inlineActive() {
			return m, m.inlineListenCmd(m.stateFor(msg.index), msg.index)
		}
		return m, nil

	case inlineDoneMsg:
		m.finalizeInline(msg.index, msg.result)
		return m, nil

	case spinTickMsg:
		return m, m.advanceSpinner()

	case tea.ColorProfileMsg:
		// The terminal's real capabilities, detected by Bubble Tea.
		// Only a change in the effective theme (colour vs notty) needs a
		// relayout; a profile refinement within colour changes nothing
		// the model renders — the output layer reduces colours itself.
		changed := effectiveThemeName(m.theme, msg.Profile) != effectiveThemeName(m.theme, m.profile)
		m.profile = msg.Profile
		if changed {
			m.relayout()
		}
		return m, nil

	case tea.KeyPressMsg:
		if cmd, handled := m.handleKey(msg); handled {
			return m, cmd
		}

	case tea.MouseMsg:
		if m.prompt.open {
			return m, nil // the prompt owns the pointer too
		}
		if cmd, handled := m.handleMouse(msg); handled {
			return m, cmd
		}
		// Wheel events belong to the viewport; everything else is ignored.
		prev := m.content.YOffset()
		m.content, _ = m.content.Update(msg)
		if m.content.YOffset() != prev {
			m.updateSpy()
		}
		return m, nil
	}

	if m.prompt.open {
		return m, nil
	}

	if m.focus == focusContent {
		prev := m.content.YOffset()
		var cmd tea.Cmd
		m.content, cmd = m.content.Update(msg)
		if m.content.YOffset() != prev {
			m.updateSpy()
		}
		return m, cmd
	}
	return m, nil
}

// handleMouse drives text selection with the left button. It reports whether
// the event was consumed; wheel events fall through to the viewport. A
// finished selection returns the command that copies it.
func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	mouse := msg.Mouse()
	switch msg.(type) {
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			return nil, false
		}
		prev := m.sel
		if p, ok := m.mousePoint(mouse); ok {
			m.sel.anchor, m.sel.head = p, p
			m.sel.set, m.sel.dragging = true, true
		} else {
			m.sel.clear()
		}
		if m.sel != prev {
			m.paintSelection()
		}
		return nil, true

	case tea.MouseMotionMsg:
		if !m.sel.dragging {
			return nil, false
		}
		if p, ok := m.mousePoint(mouse); ok && p != m.sel.head {
			m.sel.head = p
			m.paintSelection()
		}
		return nil, true

	case tea.MouseReleaseMsg:
		if !m.sel.dragging {
			return nil, false
		}
		// A release can carry the final pointer position.
		if p, ok := m.mousePoint(mouse); ok {
			m.sel.head = p
		}
		m.sel.dragging = false
		var cmd tea.Cmd
		if from, to, ok := m.sel.ordered(); ok {
			if text := selectionText(m.rawContentLines(), from, to); text != "" {
				cmd = copyToClipboard(text)
				lines := to.line - from.line + 1
				noun := "lines"
				if lines == 1 {
					noun = "line"
				}
				m.flash = fmt.Sprintf("copied %d %s from selection", lines, noun)
			}
		}
		m.sel.clear()
		m.paintSelection()
		return cmd, true
	}
	return nil, false
}

// handleKey dispatches a key to the global, outline or block handler. It
// reports whether the key was consumed.
func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.prompt.open {
		// The prompt answers before anything else, and a notice shown
		// under it (the state file's, say) stays readable meanwhile.
		return m.handlePromptKey(msg)
	}
	// A footer reaction lasts until the next key press. The handler that
	// consumes this key may set a fresh one (notably `c` below).
	m.flash = ""
	// A pending "clear all ticks" survives only the next X.
	if msg.String() != "X" {
		m.clearArmed = false
	}
	if m.settings.open {
		if cmd, handled := m.handleSettingsKey(msg); handled {
			return cmd, true
		}
		// Keys the panel passes through (ctrl+c) keep their global meaning.
		return m.handleGlobalKey(msg)
	}
	if cmd, handled := m.handleGlobalKey(msg); handled {
		return cmd, true
	}
	if m.focus == focusOutline {
		return m.handleOutlineKey(msg)
	}
	return m.handleBlockKey(msg)
}

// clearTransientState drops a mouse selection first, then block selection.
// It is the no-run behavior of Esc and the whole behavior of `v`.
func (m *Model) clearTransientState() {
	if m.sel.set {
		m.sel.clear()
		m.paintSelection()
		return
	}
	if m.blockSel >= 0 {
		m.exitBlockMode()
	}
}

// handleGlobalKey processes keys that work in every focus area.
func (m *Model) handleGlobalKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.shutdownInline()
		m.saveSession()
		return tea.Quit, true

	case ",":
		if m.out == nil {
			return nil, true
		}
		m.openSettings()
		return nil, true

	case "r":
		m.reloadDocument()
		return nil, true

	case "c":
		return m.copyBlockOutput(), true

	case "u":
		return m.copyBlockURL(), true

	case "esc":
		if m.stopForEsc() {
			// A running block owns Esc: stop it but keep the selection so
			// its output can be inspected or rerun. Pressing Esc again
			// then leaves block mode.
			return nil, true
		}
		m.clearTransientState()
		return nil, true

	case "v":
		m.clearTransientState()
		return nil, true

	case "tab":
		if m.focus == focusContent && m.outline.visible {
			m.focus = focusOutline
		} else {
			m.focus = focusContent
		}
		return nil, true

	case "shift+tab":
		m.focus = focusContent
		return nil, true

	case "space":
		m.toggleTick()
		return nil, true

	case "X":
		m.clearTicks()
		return nil, true

	case "t":
		if m.out == nil {
			return nil, true
		}
		if m.outline.tab == tabHeadings {
			m.outline.tab = tabBlocks
		} else {
			m.outline.tab = tabHeadings
		}
		m.outline.rebuild(m.doc, m.out, m.outline.width, m.ticks)
		m.jumpToSelected()
		return nil, true
	}
	return nil, false
}

// copyBlockOutput copies the focused block's output to the terminal clipboard
// as plain text. Only its own output is copied — never the code, the output
// box's separator, or another block's output.
func (m *Model) copyBlockOutput() tea.Cmd {
	if m.blockSel < 0 || !m.validBlock(m.blockSel) {
		m.flash = "select a block with ` first"
		return nil
	}
	text := ""
	if st := m.inline[m.blockSel]; st != nil {
		text = st.copiedText()
	}
	if text == "" {
		m.flash = "no output to copy — run it with enter first"
		return nil
	}
	lines := strings.Count(text, "\n") + 1
	noun := "lines"
	if lines == 1 {
		noun = "line"
	}
	m.flash = fmt.Sprintf("copied %d %s from block %d", lines, noun, m.blockSel+1)
	if st := m.inline[m.blockSel]; st != nil && st.stale {
		m.flash += " — stale output, rerun with enter to refresh"
	}
	return copyToClipboard(text)
}

// copyBlockURL copies a URL from the focused block's output. Each press
// advances to the next URL, wrapping around; the cursor belongs to the
// block's run state so a re-run starts again at the first URL.
func (m *Model) copyBlockURL() tea.Cmd {
	if m.blockSel < 0 || !m.validBlock(m.blockSel) {
		m.flash = "select a block with ` first"
		return nil
	}
	st := m.inline[m.blockSel]
	if st == nil {
		m.flash = "no URL in this block's output"
		return nil
	}
	urls := st.outputURLs()
	if len(urls) == 0 {
		m.flash = "no URL in this block's output"
		return nil
	}
	i := st.urlIndex % len(urls)
	url := urls[i]
	st.urlIndex = i + 1
	if len(urls) == 1 {
		m.flash = "copied URL: " + url
	} else {
		m.flash = fmt.Sprintf("copied URL %d/%d: %s", i+1, len(urls), url)
	}
	return copyToClipboard(url)
}

// focusedHasURL reports whether the footer should advertise the u shortcut.
func (m Model) focusedHasURL() bool {
	if m.blockSel < 0 || !m.validBlock(m.blockSel) {
		return false
	}
	st := m.inline[m.blockSel]
	return st != nil && len(st.outputURLs()) > 0
}

// handleOutlineKey moves the sidebar selection. The outline consumes every
// key while it has focus.
func (m *Model) handleOutlineKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "j", "down":
		if m.outline.move(1) {
			m.jumpToSelected()
		}
	case "k", "up":
		if m.outline.move(-1) {
			m.jumpToSelected()
		}
	case "g":
		if m.outline.first() {
			m.jumpToSelected()
		}
	case "G":
		if m.outline.last() {
			m.jumpToSelected()
		}
	case "enter":
		// Enter jumps the content to the highlighted heading.
		m.jumpToSelected()
	case "`":
		// Enter block selection at the highlighted heading.
		m.enterBlockMode()
	}
	return nil, true
}

// handleBlockKey walks executable blocks, or scrolls the content when no
// block is selected.
func (m *Model) handleBlockKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.out == nil {
		return nil, false // not laid out yet: there are no blocks to walk
	}
	if m.blockSel >= 0 {
		switch msg.String() {
		case "enter":
			if !m.canRunBlock(m.blockSel) {
				return nil, true
			}
			return m.beginInlineRun(), true
		case "down", "j":
			if m.blockSel < len(m.out.Blocks)-1 {
				m.selectBlock(m.blockSel + 1)
			}
			return nil, true
		case "up", "k":
			if m.blockSel > 0 {
				m.selectBlock(m.blockSel - 1)
			}
			return nil, true
		case "o":
			m.toggleTail()
			return nil, true
		case "left", "h":
			m.scrollOutput(-scrollStep)
			return nil, true
		case "right", "l":
			m.scrollOutput(scrollStep)
			return nil, true
		case "g":
			m.selectBlock(0)
			return nil, true
		case "G":
			m.selectBlock(len(m.out.Blocks) - 1)
			return nil, true
		}
	}

	// Backtick selects the first executable block at or after the
	// sidebar's highlighted heading.
	if m.blockSel < 0 && msg.String() == "`" && len(m.out.Blocks) > 0 {
		m.enterBlockMode()
		return nil, true
	}

	switch msg.String() {
	case "g":
		m.content.GotoTop()
		m.updateSpy()
		return nil, true
	case "G":
		m.content.GotoBottom()
		m.updateSpy()
		return nil, true
	}
	return nil, false // forwarded to the viewport
}

// resize relayouts the window and re-renders at the new width, re-anchoring
// the scroll position to the entry the reader was on.
func (m *Model) resize(w, h int) {
	m.width, m.height = w, h
	m.relayout()
}

func (m *Model) relayout() {
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		return
	}
	// Rendered lines change with the width, so absolute selection points
	// no longer refer to the same text.
	if m.laidOut {
		m.sel.clear()
	}

	// The settings panel lives in the sidebar slot, so keep that slot when
	// it is open even on terminals narrower than the usual threshold.
	m.outline.visible = m.settings.open || w >= minSidebarWidth
	sidebarW := 0
	if m.outline.visible {
		sidebarW = sidebarCols
	}
	contentW := w
	if m.outline.visible {
		contentW = w - sidebarW - gutterWidth - railWidth
	}
	contentW = max(minContentWidth, contentW)

	// One blank row above the panes, then the hairline + footer.
	bodyH := max(1, h-footerRows)
	m.paneHeight = bodyH
	m.blankRow = " "
	m.gutterRow = strings.Repeat(" ", gutterWidth)

	m.content.SetWidth(contentW)
	// The text area carries 1 padding row at its top and bottom — the
	// same insets as the sidebar — so the viewport shows the body
	// height minus those two rows.
	m.content.SetHeight(max(1, bodyH-paneInsets))

	th := m.theme
	if !m.colorEnabled() {
		th = theme.Notty
	}
	if m.out == nil || m.outDoc != m.doc || m.outWidth != contentW || m.outTheme != th.Name {
		m.out = render.Render(m.doc, contentW, th)
		m.outDoc, m.outWidth, m.outTheme = m.doc, contentW, th.Name
	}

	if m.out != nil {
		for index := range m.inline {
			m.rebuildInlineBox(index)
		}
		m.setContent()
		m.outline.rebuild(m.doc, m.out, sidebarW, m.ticks)
	}

	if m.blockSel >= 0 {
		m.revealBlock()
	} else if m.laidOut && len(m.outline.entries) > 0 {
		sel := clamp(m.outline.sel, -1, len(m.outline.entries)-1)
		m.outline.sel = sel
		m.jumpToSelected()
	} else {
		m.content.SetYOffset(0)
		if m.laidOut {
			m.updateSpy()
		} else {
			// The first layout starts at the top with the cursor on the
			// title row, so the first thing space or enter acts on is the
			// top of the document, not whatever heading happens to be near
			// the bottom of a short one.
			m.outline.sel = -1
		}
	}
	m.laidOut = true
}

// jumpToSelected scrolls the content so the selected sidebar entry sits at
// the top of the viewport. It is cursor-driven: the scroll-spy must not
// re-derive the selection from the resulting scroll position (near the
// document's end the viewport pins at the bottom, which would otherwise
// snap the cursor to the last entry).
func (m *Model) jumpToSelected() {
	if m.out == nil {
		return
	}
	if m.outline.sel < 0 {
		// The title row: jump to the very top of the document.
		m.content.SetYOffset(0)
		return
	}
	if m.outline.sel >= len(m.outline.entries) {
		return
	}
	y := clamp(m.displayLine(m.outline.entries[m.outline.sel].renderLine)-1, 0, m.maxScroll())
	m.content.SetYOffset(y)
}

// enterBlockMode selects the first executable block at or after the
// sidebar's highlighted heading — the document's first when none follows —
// and moves focus to the text area, where the arrows walk the blocks.
// Nothing scrolls: the indicator moves to the block where it stands.
func (m *Model) enterBlockMode() {
	if m.out == nil || len(m.out.Blocks) == 0 {
		return
	}
	m.blockSel = 0
	if m.outline.sel >= 0 && m.outline.sel < len(m.outline.entries) {
		line := m.outline.entries[m.outline.sel].renderLine
		for i, b := range m.out.Blocks {
			if b.Line >= line {
				m.blockSel = i
				break
			}
		}
	}
	m.focus = focusContent
	m.selectBlock(m.blockSel)
}

// selectBlock moves the block cursor, reveals it when necessary, and keeps
// the sidebar highlight on the heading whose section owns that block.
func (m *Model) selectBlock(index int) {
	m.blockSel = index
	m.setContent()
	m.revealBlock()
	if heading := m.headingForBlock(); heading >= 0 {
		m.outline.sel = heading
	}
	m.saveSessionThrottled() // cursor moves are frequent; quitting saves the last one
}

// exitBlockMode leaves executable-block selection and highlights the
// heading the selected block belongs to.
func (m *Model) exitBlockMode() {
	idx := m.headingForBlock()
	m.blockSel = -1
	m.setContent()
	if idx >= 0 {
		m.outline.sel = idx
	}
	m.jumpToSelected()
	m.saveSessionThrottled()
}

// headingForBlock returns the outline entry index of the heading containing
// the selected block (the last heading at or above its badge line), or -1
// when the block sits in the title's section.
func (m *Model) headingForBlock() int {
	if !m.validBlock(m.blockSel) {
		return -1
	}
	line := m.out.Blocks[m.blockSel].Line
	idx := -1
	for i, e := range m.outline.entries {
		if e.renderLine <= line {
			idx = i
		} else {
			break
		}
	}
	return idx
}

// revealBlock scrolls the content only as far as needed to bring the
// selected block into view — if it is already fully visible, nothing
// moves: the indicator travels, the text stays put.
func (m *Model) revealBlock() {
	if !m.validBlock(m.blockSel) {
		return
	}
	bm := m.out.Blocks[m.blockSel]
	top := m.content.YOffset()
	bottom := top + m.content.Height()
	// Compare in display coordinates, accounting for an inline output box
	// inserted earlier in the document.
	line, end := m.displayLine(bm.Line), m.displayLine(bm.End)
	switch {
	case line >= top && end <= bottom:
		return // already fully visible
	case line < top:
		// Above the viewport: pin its badge to the top.
		m.content.SetYOffset(clamp(line, 0, m.maxScroll()))
	default:
		// Below the viewport: pin its last line to the bottom.
		m.content.SetYOffset(clamp(end-m.content.Height(), 0, m.maxScroll()))
	}
}

func (m *Model) maxScroll() int {
	if m.out == nil {
		return 0
	}
	return max(0, len(m.rawContentLines())-m.content.Height())
}

// updateSpy mirrors the content scroll position into the sidebar cursor:
// one unified "current position".
func (m *Model) updateSpy() {
	if m.out == nil {
		return
	}
	off := m.content.YOffset() + 1
	idx := -1
	if m.outline.tab == tabHeadings {
		// Entries carry the rendered line of their heading. The first h1
		// has no entry, so nothing is selected in its section.
		lines := make([]int, len(m.outline.entries))
		for i, e := range m.outline.entries {
			lines[i] = m.displayLine(e.renderLine)
		}
		idx = lastAtOrBefore(lines, off)
		if m.content.AtBottom() && len(lines) > 0 {
			idx = len(lines) - 1
		}
	} else {
		lines := make([]int, len(m.out.Blocks))
		for i, b := range m.out.Blocks {
			lines[i] = m.displayLine(b.Line)
		}
		idx = lastAtOrBefore(lines, off)
		if m.content.AtBottom() && len(lines) > 0 {
			idx = len(lines) - 1
		}
	}
	m.outline.sel = idx
}

// lastAtOrBefore returns the index of the last value <= off, or -1.
func lastAtOrBefore(values []int, off int) int {
	idx := -1
	for i, v := range values {
		if v > off {
			break
		}
		idx = i
	}
	return idx
}

// View renders the full screen: the reading panes on the left and a
// full-height sidebar on the right that carries the file path in its footer.
// The finished frame is painted with the theme's canvas so no cell falls
// back to the terminal's own background.
func (m Model) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "exmd — " + termsafe.Strip(m.doc.HeadingText())
	return v
}

// frame renders the screen content.
func (m Model) frame() string {
	if !m.laidOut {
		return m.paintCanvas("Loading…")
	}
	var body string
	if m.width < minViewWidth || m.height < minViewHeight {
		body = m.content.View()
	} else {
		left := m.leftPaneView()
		if !m.outline.visible {
			body = left
		} else {
			body = lipgloss.JoinHorizontal(lipgloss.Top, left, m.rightPaneView())
		}
	}
	if m.prompt.open {
		body = overlayCentered(body, m.promptView(m.height), m.width)
	}
	return m.paintCanvas(body)
}

// paintMemo holds the last painted frame and the body that produced it.
type paintMemo struct {
	body   string
	result string
	width  int
	theme  string
}

// paintCanvas applies the active theme's background to a finished frame.
// In notty mode the frame is left untouched, so it stays plain text.
// An unchanged body (the common case after a no-op message) reuses the
// last result instead of repainting every line.
func (m Model) paintCanvas(view string) string {
	if !m.colorEnabled() {
		return view
	}
	if c := m.paintMemo; c != nil && c.body == view && c.width == m.width && c.theme == m.theme.Name {
		return c.result
	}
	painted := render.PaintCanvas(view, m.width, m.theme)
	if c := m.paintMemo; c != nil {
		*c = paintMemo{body: view, result: painted, width: m.width, theme: m.theme.Name}
	}
	return painted
}

// leftPaneView is the reading area plus its footer rows. Without a sidebar
// the file path stays on the right of the footer; with one, the path moves
// into the sidebar's own footer.
func (m Model) leftPaneView() string {
	width := m.width
	var body string
	if m.outline.visible {
		width = railWidth + m.content.Width() + gutterWidth
		gutter := make([]string, m.paneHeight)
		for i := range gutter {
			gutter[i] = m.gutterRow
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top,
			m.railView(), m.paddedContent(), strings.Join(gutter, "\n"))
	} else {
		body = m.paddedContent()
	}

	// While settings are open their hints live in the sidebar footer, so
	// the left band stays empty unless there is a reaction to show. The
	// resume prompt carries its own keys.
	hints := ""
	if !m.settings.open && !m.prompt.open {
		hints = m.keyHints()
	}
	if m.flash != "" {
		hints = termsafe.Visible(m.flash)
	}
	text := "  " + hints
	if !m.outline.visible {
		text = composeLeftRight(text, termsafe.Visible(m.doc.Path), width)
	} else {
		text = padRow(text, width)
	}

	footerStyle := m.styles.footerBar
	blank := footerStyle.Render(strings.Repeat(" ", width))
	return body + "\n" + blank + "\n" + footerStyle.Render(text) + "\n" + blank
}

// rightPaneView is the sidebar. The file path sits left-aligned in its
// footer band; settings replace it with their own hints.
func (m Model) rightPaneView() string {
	if m.settings.open {
		hints := m.settingsFooterText()
		style := m.styles.sideFooterBand
		blank := style.Width(m.outline.width).Render("")
		text := style.Render(padRow("  "+hints, m.outline.width))
		return m.settingsView(m.paneHeight) + "\n" + blank + "\n" + text + "\n" + blank
	}

	pathStyle := m.styles.rowMuted
	if m.focus == focusOutline {
		pathStyle = m.styles.row
	}
	path := "  " + ansi.Truncate(termsafe.Visible(m.doc.Path), max(1, m.outline.width-3), "…")
	blank := pathStyle.Width(m.outline.width).Render("")
	return m.outlineView() + "\n" + blank + "\n" + pathStyle.Render(padRow(path, m.outline.width)) + "\n" + blank
}

// footerForeground picks the brightest/most readable theme text token for a
// derived footer surface.
func footerForeground(th theme.Theme, surface theme.Color) theme.Color {
	return theme.ReadableOn(surface, th.Bright, th.Text, th.Soft, th.TextMuted)
}

// padRow pads a styled row to a visible width without disturbing its colors.
func padRow(s string, width int) string {
	if w := ansi.StringWidth(s); w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return ansi.Truncate(s, width, "…")
}

// keyHints reports only the keys relevant to the current context, as plain
// text: the footer paints the whole band with one style.
func (m Model) keyHints() string {
	if m.settings.open {
		return m.settingsFooterText()
	}
	var hints []string
	switch {
	case m.inlineActive() && !m.allowParallelRuns:
		// Single-run mode: the running block owns the footer. With
		// multiple runs allowed the block hints below stay, so the
		// reader can walk to the next block while others run.
		hints = []string{"esc stop", "q quit"}
	case m.blockSel >= 0:
		hints = []string{"j/k blocks", "enter run", "c copy"}
		// The tail toggle sits early so a narrow footer does not cut it.
		if hint := m.tailHint(); hint != "" {
			hints = append(hints, hint)
		}
		if hint := m.scrollHint(); hint != "" {
			hints = append(hints, hint)
		}
		escHint := "esc back"
		if m.blockActive(m.blockSel) && m.allowParallelRuns {
			escHint = "esc stop"
		}
		hints = append(hints, "r reload", escHint, "q quit")
	case m.focus == focusOutline:
		hints = []string{"j/k navigate", "enter jump", "space tick", "` blocks", "tab content", "r reload", "q quit"}
	default:
		hints = []string{"j/k scroll", "space tick", "drag copy", "tab outline", "` blocks", "r reload", "q quit"}
	}
	if m.blockSel >= 0 && m.out != nil {
		if st := m.inline[m.blockSel]; st != nil && st.stale {
			hints = append(hints, "stale — enter rerun")
		}
	}
	if m.focusedHasURL() {
		hints = append(hints, "u url")
	}
	return strings.Join(hints, " · ")
}

// paddedContent wraps the viewport with the pane's top and bottom padding
// rows — the same one-row insets the sidebar carries internally — so the
// document's first and last visible lines never touch the pane's edges.
func (m Model) paddedContent() string {
	rows := make([]string, m.paneHeight)
	for i := range rows {
		rows[i] = m.blankRow
	}
	copy(rows[1:], strings.Split(m.content.View(), "\n"))
	return strings.Join(rows, "\n")
}

// railView builds the one-column rail at the left edge of the text area.
// With an executable block selected it carries a primary bar spanning the
// whole block (its badge through its last line); otherwise a bar beside the
// selected heading's line. The bar tracks the selection whether it came
// from the cursor or the scroll-spy, and renders nothing when nothing is
// selected. Rows span the pane; the content's top padding row shifts bars
// one row down from the viewport row.
func (m Model) railView() string {
	rows := make([]string, m.paneHeight)
	for i := range rows {
		rows[i] = m.blankRow
	}
	if m.out == nil {
		return strings.Join(rows, "\n")
	}

	mark := func(start, end int, style lipgloss.Style) {
		for r := start; r < end; r++ {
			if r >= 0 && r < m.paneHeight {
				rows[r] = style.Render("▌")
			}
		}
	}
	blockRows := func(index int) (int, int) {
		bm := m.out.Blocks[index]
		start := m.displayLine(bm.Line+1) - m.content.YOffset() + 1
		return start, m.displayLine(bm.End) - m.content.YOffset() + 1
	}

	// Outside block selection, the bar sits beside the heading the
	// scroll-spy is on.
	if m.blockSel < 0 && m.outline.sel >= 0 && m.outline.sel < len(m.outline.entries) {
		// The heading's rendered line index (0-based in out.Lines) as a
		// pane row: the jump scrolls to renderLine-1, and the pane's top
		// padding row shifts it one further.
		r := m.displayLine(m.outline.entries[m.outline.sel].renderLine) - m.content.YOffset() + 1
		mark(r, r+1, m.styles.gutterBar)
	}

	// Every executed block keeps its status bar while the reader moves.
	now := time.Now()
	for index, st := range m.inline {
		if st == nil || !m.validBlock(index) || (!st.active && !st.done) {
			continue
		}
		style := m.styles.railDone
		switch st.state(now) {
		case runRunning:
			style = m.styles.railRun
		case runFailed:
			style = m.styles.railFail
		}
		start, end := blockRows(index)
		mark(start, end, style)
	}

	// With color, the selected block shows on its code background. Without
	// it there is no background to change, so a plain bar marks the block.
	if m.blockSel >= 0 && m.blockSel < len(m.out.Blocks) && !m.colorEnabled() {
		start, end := blockRows(m.blockSel)
		mark(start, end, lipgloss.NewStyle())
	}
	return strings.Join(rows, "\n")
}

// setContent installs the document lines, with the inline output box spliced
// under its block, into the viewport.
func (m *Model) setContent() {
	m.updateShifts()
	m.raw = m.buildContentLines()
	m.paintSelection()
}

// paintSelection reinstalls the cached content with the current mouse
// selection highlighted. A drag only changes the highlight, so it skips
// rebuilding the document. The lines go in as a slice (SetContentLines)
// rather than a joined string the viewport would split again. The slice
// is never mutated by the viewport: content lines contain no \r or \n
// (rendered lines are split on \n and sanitised, output lines are cleaned
// the same way), which is the only case in which SetContentLines edits
// the slice it is given.
func (m *Model) paintSelection() {
	m.content.SetContentLines(m.contentLines())
}

// updateShifts caches how many output rows each rendered line gains from
// inline boxes, in one pass over the lines plus one per box.
func (m *Model) updateShifts() {
	if m.out == nil {
		m.shifts = nil
		return
	}
	shifts := make([]int, len(m.out.Lines)+1)
	for index, st := range m.inline {
		if st == nil || len(st.box) == 0 || !m.validBlock(index) {
			continue
		}
		if end := m.out.Blocks[index].End; end < len(shifts) {
			shifts[end] += len(st.box)
		}
	}
	for line := 1; line < len(shifts); line++ {
		shifts[line] += shifts[line-1]
	}
	m.shifts = shifts
}

// rawContentLines returns the rendered document with the inline output
// boxes spliced in, without selection styling. The result is shared with
// the cache: callers must not modify it.
func (m Model) rawContentLines() []string {
	if m.raw != nil {
		return m.raw
	}
	return m.buildContentLines()
}

// buildContentLines splices each inline output box in at the end of its
// block.
func (m Model) buildContentLines() []string {
	if m.out == nil {
		return nil
	}
	inserts := m.inlineInsertions()
	suffixes := make(map[int]string)
	now := time.Now()
	for index, block := range m.out.Blocks {
		if s := m.labelSuffix(index, now); s != "" {
			suffixes[block.Line] = s
		}
	}
	lines := m.out.Lines
	if m.validBlock(m.blockSel) {
		// The selected block's code rows come from their own render on the
		// selected shade; its output box keeps the normal one.
		bm := m.out.Blocks[m.blockSel]
		if rows := m.selectedBlockRows(m.blockSel); len(rows) == bm.End-bm.Line-1 {
			lines = append([]string(nil), lines...)
			copy(lines[bm.Line+1:bm.End], rows)
		}
	}
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		if suffix, ok := suffixes[i]; ok {
			// The marker follows the label; a label too long for the pane
			// gives way so the marker always shows.
			if room := m.content.Width() - ansi.StringWidth(suffix); ansi.StringWidth(l) > room {
				l = ansi.Truncate(l, max(0, room), "…")
			}
			l += suffix
		}
		out = append(out, l)
		out = append(out, inserts[i]...)
	}
	return out
}

// selRowsCache holds the memoised selected-shade rows of one block.
type selRowsCache struct {
	doc   *doc.Document
	block int
	width int
	theme string
	rows  []string
}

// selectedBlockRows returns the selected block's code rows on the selected
// shade, rendering (and memoising) them on first use per document, block,
// width and theme. Nil when colour is off or the height does not match
// the block's normal rows, in which case no selected shade is shown —
// the same rule the eager render in Render used.
func (m Model) selectedBlockRows(index int) []string {
	if !m.colorEnabled() || !m.validBlock(index) || index >= len(m.doc.Blocks) {
		return nil
	}
	width := m.content.Width()
	c := m.selRowsCache
	if c != nil && c.doc == m.doc && c.block == index && c.width == width && c.theme == m.theme.Name {
		if len(c.rows) == m.out.Blocks[index].End-m.out.Blocks[index].Line-1 {
			return c.rows
		}
		return nil
	}
	rows := render.SelectedRows(m.doc, m.doc.Blocks[index], width, m.theme)
	if c != nil {
		*c = selRowsCache{doc: m.doc, block: index, width: width, theme: m.theme.Name, rows: rows}
	}
	if len(rows) == m.out.Blocks[index].End-m.out.Blocks[index].Line-1 {
		return rows
	}
	return nil
}

// labelSuffix is the status shown after an executed block's label: a
// spinner while it runs, ✓ or ✗ once it finished, and a note when its
// output is stale.
func (m Model) labelSuffix(index int, now time.Time) string {
	st := m.inline[index]
	if st == nil {
		return ""
	}
	var s string
	switch {
	case !st.active && !st.done:
	case st.state(now) == runRunning:
		s = "  " + m.styles.markRun.Render(spinnerFrame(m.spin)+" running")
	case st.state(now) == runFailed:
		s = "  " + m.styles.markFail.Render("✗ "+st.failure())
	default:
		s = "  " + m.styles.markDone.Render("✓")
	}
	if st.stale && len(st.lines) > 0 {
		s += m.styles.markNote.Render("  · stale")
	}
	return s
}

// contentLines returns what the viewport shows: the document plus the
// highlighted span of an active mouse selection.
func (m Model) contentLines() []string {
	raw := m.rawContentLines()
	from, to, ok := m.sel.ordered()
	if !ok {
		return raw
	}
	out := append([]string(nil), raw...)
	for line := from.line; line <= to.line && line < len(out); line++ {
		lo, hi := 0, ansi.StringWidth(out[line])
		if line == from.line {
			lo = from.col
		}
		if line == to.line {
			hi = to.col
		}
		out[line] = highlightSelection(out[line], lo, hi)
	}
	return out
}

// displayLine maps a rendered line index to its position after all inline
// output boxes spliced before it.
func (m Model) displayLine(line int) int {
	if len(m.shifts) == 0 {
		return line
	}
	if line < 0 {
		return line
	}
	if line >= len(m.shifts) {
		line = len(m.shifts) - 1
	}
	return line + m.shifts[line]
}

func (m Model) outlineView() string {
	return m.outline.view(m.paneHeight, m.focus == focusOutline, m.styles)
}

// composeLeftRight joins a left and right segment on one row, truncating the
// left when the row is too narrow.
func composeLeftRight(left, right string, width int) string {
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	gap := width - lw - rw - 2
	if gap < 1 {
		maxLeft := width - rw - 2
		if maxLeft < 1 {
			return ansi.Truncate(left, width, "…")
		}
		left = ansi.Truncate(left, maxLeft, "…")
		lw = ansi.StringWidth(left)
		gap = width - lw - rw - 2
		if gap < 1 {
			return left
		}
	}
	return left + strings.Repeat(" ", gap) + right
}

// validBlock reports whether i selects a rendered executable block.
func (m Model) validBlock(i int) bool {
	return m.out != nil && i >= 0 && i < len(m.out.Blocks)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// colorEnabled reports whether content may carry ANSI color: the terminal
// must support color and the active theme must not be notty.
func (m Model) colorEnabled() bool {
	return m.profile > colorprofile.ASCII && m.theme.Name != theme.Notty.Name
}

// effectiveThemeName is the name of the theme relayout renders with for a
// given profile: notty whenever the terminal cannot show colour.
func effectiveThemeName(th theme.Theme, profile colorprofile.Profile) string {
	if profile <= colorprofile.ASCII {
		return theme.Notty.Name
	}
	return th.Name
}
