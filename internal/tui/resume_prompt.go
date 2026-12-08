package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/termsafe"
)

// resumeChoice is one answer to the resume prompt.
type resumeChoice int

const (
	resumeChoiceResume resumeChoice = iota
	resumeChoiceFresh
	resumeChoiceDelete
)

// resumePrompt is the question asked when a saved session exists for this
// document and state file. While it is open it owns every key and mouse
// event, so nothing behind it can run, reload or save.
type resumePrompt struct {
	open    bool
	cursor  int
	choices []resumeChoice
	// snap is the snapshot that can be restored; nil when the saved
	// session is unusable, in which case reason says why.
	snap   *session.Snapshot
	reason string
}

// WithResumePrompt returns the model asking whether to restore a saved
// session. snap is the snapshot found for this document and state file, and
// reason is set when one was found but could not be read at all. With
// neither, the model is unchanged and no question is asked.
func (m Model) WithResumePrompt(snap *session.Snapshot, reason string) Model {
	if snap == nil && reason == "" {
		return m
	}
	p := resumePrompt{open: true, snap: snap, reason: reason}
	if p.snap != nil {
		if _, err := p.snap.Plan(m.doc); err != nil {
			p.snap, p.reason = nil, session.Cause(err)
		}
	}
	if p.snap != nil {
		p.choices = []resumeChoice{resumeChoiceResume, resumeChoiceFresh, resumeChoiceDelete}
	} else {
		p.choices = []resumeChoice{resumeChoiceFresh, resumeChoiceDelete}
	}
	m.prompt = p
	return m
}

// WithResumedSession returns the model with a saved session already
// restored, without asking: `exmd resume` has already chosen it. Apply it
// after WithState so the snapshot keeps this run's state file.
func (m Model) WithResumedSession(snap *session.Snapshot) Model {
	if snap == nil {
		return m
	}
	m.resumeFrom(snap)
	return m
}

// handlePromptKey answers the resume prompt. It reports that every key was
// consumed, so the document behind it stays untouched.
func (m *Model) handlePromptKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "q", "ctrl+c":
		// Nothing has started, so nothing is saved: the saved session
		// stays exactly as it is.
		return tea.Quit, true
	case "esc":
		m.answerPrompt(resumeChoiceFresh)
	case "j", "down", "tab":
		m.prompt.cursor = min(m.prompt.cursor+1, len(m.prompt.choices)-1)
	case "k", "up", "shift+tab":
		m.prompt.cursor = max(m.prompt.cursor-1, 0)
	case "enter":
		m.answerPrompt(m.prompt.choices[m.prompt.cursor])
	}
	return nil, true
}

// answerPrompt closes the prompt and does what the choice says.
func (m *Model) answerPrompt(choice resumeChoice) {
	snap := m.prompt.snap
	m.prompt = resumePrompt{}
	switch choice {
	case resumeChoiceResume:
		if snap != nil {
			m.resumeFrom(snap)
		}
	case resumeChoiceDelete:
		if err := session.Delete(m.doc.Path, m.statePath); err != nil {
			m.leadNotice("cannot delete the saved session: " + err.Error())
		} else {
			m.leadNotice("saved session deleted")
		}
	case resumeChoiceFresh:
		// The saved session is left alone: nothing is written until a
		// block runs (see Model.sessionStarted).
	}
	// Restoring fills the inline boxes and moves the cursor, so the
	// document has to be laid out again.
	m.relayout()
}

// leadNotice shows text in the footer ahead of any notice already there. The
// footer cuts long text at the end, so the outcome of the answer comes first
// and the launch messages (the state file, .env) follow it.
func (m *Model) leadNotice(text string) {
	if m.flash != "" {
		text += " — " + m.flash
	}
	m.flash = text
}

// promptWidth is the width of the prompt box.
func (m Model) promptWidth() int {
	w := clamp(m.width-8, 36, 68)
	return min(w, max(1, m.width))
}

// promptTitle is the headline of the prompt.
func (m Model) promptTitle() string {
	if m.prompt.snap == nil {
		return "Saved session cannot be restored"
	}
	return "Saved session found"
}

// promptDetails are the lines under the headline.
func (m Model) promptDetails() []string {
	if s := m.prompt.snap; s != nil {
		withOutput := 0
		for _, b := range s.Blocks {
			if len(b.Lines) > 0 {
				withOutput++
			}
		}
		lines := []string{fmt.Sprintf("saved %s · %d block(s) with output",
			s.UpdatedAt.Local().Format("2006-01-02 15:04"), withOutput)}
		if m.statePath != "" {
			lines = append(lines, "variables come from "+termsafe.Visible(m.statePath)+" as it is now")
		} else {
			lines = append(lines, "no state file — only --set values carry over")
		}
		return lines
	}
	return []string{termsafe.Visible(m.prompt.reason)}
}

// promptChoiceLabel is the text of one answer.
func promptChoiceLabel(c resumeChoice) string {
	switch c {
	case resumeChoiceResume:
		return "Resume — restore block outputs and the selected block"
	case resumeChoiceFresh:
		return "Start fresh — open the document empty"
	default:
		return "Delete saved session"
	}
}

// promptView renders the prompt box in at most maxRows rows. It carries no
// border: like the rest of the viewer, a raised background separates it from
// the document behind it. When the terminal is short, parts are dropped in
// this order: the detail lines, the blank padding rows, the key hints and
// finally the title. The answers themselves always stay.
func (m Model) promptView(maxRows int) string {
	w := m.promptWidth()
	inner := max(1, w-4)

	surface := lipgloss.NewStyle().
		Background(lipgloss.Color(string(m.theme.BackgroundElement))).
		Foreground(lipgloss.Color(string(m.theme.Text)))
	title := surface.Bold(true).Foreground(lipgloss.Color(string(m.theme.Bright)))
	muted := surface.Foreground(lipgloss.Color(string(m.theme.TextMuted)))
	reason := surface.Foreground(lipgloss.Color(string(m.theme.Warning)))
	selected := lipgloss.NewStyle().
		Background(lipgloss.Color(string(m.theme.Primary))).
		Foreground(lipgloss.Color(string(m.theme.Background))).
		Bold(true)

	row := func(style lipgloss.Style, text string) string {
		return style.Render("  " + fitCells(text, inner) + "  ")
	}
	pad := surface.Render(strings.Repeat(" ", w))

	detailStyle := muted
	if m.prompt.snap == nil {
		detailStyle = reason
	}
	var details []string
	for _, line := range m.promptDetails() {
		// Words stay whole and paths break after a slash; only a word
		// longer than the box is cut.
		for _, part := range strings.Split(ansi.Wrap(line, inner, " /"), "\n") {
			details = append(details, row(detailStyle, part))
		}
	}
	choices := make([]string, len(m.prompt.choices))
	for i, c := range m.prompt.choices {
		style := surface
		if i == m.prompt.cursor {
			style = selected
		}
		choices[i] = row(style, promptChoiceLabel(c))
	}

	showDetails, showPad, showHint, showTitle := true, true, true, true
	size := func() int {
		n := len(choices)
		if showDetails {
			n += len(details)
		}
		if showPad {
			n += 4
		}
		if showHint {
			n++
		}
		if showTitle {
			n++
		}
		return n
	}
	for _, drop := range []*bool{&showDetails, &showPad, &showHint, &showTitle} {
		if size() <= maxRows {
			break
		}
		*drop = false
	}

	var rows []string
	add := func(r ...string) { rows = append(rows, r...) }
	if showPad {
		add(pad)
	}
	if showTitle {
		add(row(title, m.promptTitle()))
	}
	if showDetails {
		add(details...)
	}
	if showPad {
		add(pad)
	}
	add(choices...)
	if showPad {
		add(pad)
	}
	if showHint {
		add(row(muted, "j/k move · enter choose · esc start fresh · q quit"))
	}
	if showPad {
		add(pad)
	}
	return strings.Join(rows, "\n")
}

// overlayCentered draws box over base, centered, leaving the rows around it
// as they are. Rows are cut by display columns, so escape sequences in the
// document are never split.
func overlayCentered(base, box string, width int) string {
	baseLines := strings.Split(base, "\n")
	boxLines := strings.Split(box, "\n")
	boxWidth := 0
	for _, line := range boxLines {
		boxWidth = max(boxWidth, ansi.StringWidth(line))
	}
	left := max(0, (width-boxWidth)/2)
	top := max(0, (len(baseLines)-len(boxLines))/2)
	for i, line := range boxLines {
		row := top + i
		if row >= len(baseLines) {
			break
		}
		under := baseLines[row]
		baseLines[row] = ansi.Cut(under, 0, left) + line + ansi.Cut(under, left+boxWidth, max(left+boxWidth, ansi.StringWidth(under)))
	}
	return strings.Join(baseLines, "\n")
}
