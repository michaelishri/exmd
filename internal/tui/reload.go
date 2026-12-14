package tui

import (
	"fmt"

	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/session"
)

// reloadDocument re-reads the document and the state file from disk and
// replays the current session against them. Executable blocks are matched by content key: unchanged
// runs keep their output, changed runs start fresh, and outputs that depended
// on changed state are marked stale.
func (m *Model) reloadDocument() {
	if m.inlineActive() {
		m.flash = "stop the running blocks first (esc), then reload"
		return
	}
	res, err := doc.Load(m.doc.Path)
	if err != nil {
		m.flash = "reload failed: " + err.Error()
		return
	}
	// Pre-flight runs again: a script or interpreter may have gone away
	// since the document was opened.
	res.Preflight()
	if res.HasErrors() {
		errs, _ := res.Counts()
		m.flash = fmt.Sprintf("reload failed: %d error(s) in document", errs)
		return
	}
	res.Sort()

	// Remember the heading the reader was on; outline indices shift when a
	// document changes, so restore it by label after the rebuild.
	heading := ""
	if m.outline.sel >= 0 && m.outline.sel < len(m.outline.entries) {
		heading = m.outline.entries[m.outline.sel].label
	}

	oldSel, oldOffset := m.blockSel, m.content.YOffset()

	m.captureSnapshot()
	if m.snap == nil {
		m.flash = "reload failed: no session to replay"
		return
	}
	plan, err := m.snap.Plan(res.Doc)
	if err != nil {
		m.flash = "reload failed: " + err.Error()
		return
	}

	// The state file may have been edited since the run began: its variables
	// are read again, and a file that no longer parses stops the reload.
	if err := m.rereadState(); err != nil {
		m.flash = "reload failed: " + err.Error()
		return
	}

	// No run is in flight here (see the guard above), and finished runs
	// have already closed their own sessions.
	m.doc = res.Doc
	m.blockKeys = session.BlockKeys(res.Doc)
	// Rebuild inline state from the plan: blocks whose identity changed have
	// no restored entry and must start completely fresh.
	m.inline = map[int]*inlineState{}
	interrupted := m.adoptPlan(plan)
	// An edited block has a new identity, so the plan cannot find it; the
	// cursor stays at the same position instead of vanishing.
	if plan.BlockSel < 0 && oldSel >= 0 && len(res.Doc.Blocks) > 0 {
		m.blockSel = min(oldSel, len(res.Doc.Blocks)-1)
		m.snap.BlockSel = m.blockSel
		m.snap.BlockSelKey = m.blockKeys[m.blockSel]
	}

	m.relayout()
	if m.blockSel >= 0 {
		// Block mode: the text stays where it was, only moving as far as
		// needed to keep the selected block in view.
		m.content.SetYOffset(clamp(oldOffset, 0, m.maxScroll()))
		m.revealBlock()
	} else if heading != "" {
		for i, entry := range m.outline.entries {
			if entry.label == heading {
				m.outline.sel = i
				m.jumpToSelected()
				break
			}
		}
	}
	m.saveSession()

	summary := fmt.Sprintf("reloaded — %d changed block(s), %d stale output(s)",
		len(plan.Changed), len(plan.Stale))
	if m.statePath != "" {
		summary += ", state file re-read"
	}
	if interrupted > 0 {
		summary += fmt.Sprintf(", %d interrupted run(s) stopped", interrupted)
	}
	m.flash = summary
}
