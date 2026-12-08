package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/session"
)

// promptViewer opens path with the resume prompt showing what the launcher
// found: snap is the saved session, reason says why one could not be read.
func promptViewer(t *testing.T, path string, snap *session.Snapshot, reason string) Model {
	t.Helper()
	m := New(mustLoadDoc(t, path), nil).WithResumePrompt(snap, reason)
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return mm.(Model)
}

// savedSessionFor runs the first block of path, quits, and returns the
// session saved for it.
func savedSessionFor(t *testing.T, path string) *session.Snapshot {
	t.Helper()
	m := newViewerFromDoc(t, 120, 40, path, nil)
	m = runBlockAt(t, m, 0)
	m.shutdownInline()
	m.saveSession()
	return savedSnapshotFor(t, path)
}

// TestNoPromptWithoutASavedSession: opening a document nothing was saved for
// asks nothing.
func TestNoPromptWithoutASavedSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := promptViewer(t, acceptanceDoc(t), nil, "")
	if m.prompt.open {
		t.Fatal("a prompt appeared without a saved session")
	}
	if view := m.View().Content; strings.Contains(view, "Saved session") {
		t.Fatal("the view mentions a saved session")
	}
}

// TestPromptOffersResumeFreshAndDelete: a saved session is announced with
// what it holds, and all three answers are on offer.
func TestPromptOffersResumeFreshAndDelete(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)

	m := promptViewer(t, path, snap, "")
	if !m.prompt.open {
		t.Fatal("no prompt for a saved session")
	}
	if len(m.prompt.choices) != 3 {
		t.Fatalf("choices = %v, want resume, fresh and delete", m.prompt.choices)
	}
	view := m.View().Content
	for _, want := range []string{
		"Saved session found", "Resume", "Start fresh — open the document empty", "Delete saved session",
		"1 block(s) with output", "no state file",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the prompt is missing %q:\n%s", want, view)
		}
	}
}

// TestResumeThroughPrompt: answering Resume restores the output, the status
// and the selected block, and the next block sees the state file's variables.
func TestResumeThroughPrompt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)

	m, statePath := withState(t, newViewerFromDoc(t, 120, 40, path, nil), resumeState)
	if got := readFile(t, statePath); got != resumeState {
		t.Fatalf("state file = %q", got)
	}
	m = runBlockAt(t, m, 0)
	m.shutdownInline()
	m.saveSession()
	snap, err := session.Load(path, statePath)
	if err != nil || snap == nil {
		t.Fatalf("no session saved for the state file: %v %v", snap, err)
	}

	restored := withStateAt(t, New(mustLoadDoc(t, path), nil), statePath)
	restored = restored.WithResumePrompt(snap, "")
	mm, _ := restored.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	restored = mm.(Model)
	restored = pressKey(restored, tea.KeyPressMsg{Code: tea.KeyEnter})

	if restored.prompt.open {
		t.Fatal("the prompt stayed open")
	}
	if !strings.Contains(restored.flash, "session resumed") {
		t.Fatalf("no resume summary: %q", restored.flash)
	}
	if st := restored.inline[0]; st == nil || !st.done ||
		!strings.Contains(strings.Join(st.lines, "\n"), "one done") {
		t.Fatalf("block output was not restored: %+v", restored.inline[0])
	}
	if restored.blockSel != 0 {
		t.Fatalf("selected block = %d, want 0", restored.blockSel)
	}
	if !strings.Contains(restored.View().Content, "one done") {
		t.Fatal("the restored output is not on screen")
	}

	// The variables come from the state file, not from the snapshot.
	restored = runBlockAt(t, restored, 1)
	if out := strings.Join(restored.inline[1].lines, "\n"); !strings.Contains(out, "two sees [hello from one] [default]") {
		t.Fatalf("resumed run lost the variable: %q", out)
	}
}

// TestStartFreshKeepsTheSavedSession: choosing Start fresh (here through
// esc) leaves the saved session exactly as it was until a block runs.
func TestStartFreshKeepsTheSavedSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)
	snapPath, err := session.Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatal(err)
	}

	m := promptViewer(t, path, snap, "")
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.prompt.open {
		t.Fatal("esc did not answer the prompt")
	}
	if len(m.inline) != 0 {
		t.Fatalf("starting fresh restored blocks: %v", m.inline)
	}
	// Moving around and quitting must not touch the saved session either.
	m = pressKey(m, runeKey('`'))
	m = pressKey(m, runeKey('q'))
	after, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("starting fresh rewrote the saved session")
	}

	// The first run replaces it.
	m = runBlockAt(t, m, 0)
	if s := savedSnapshotFor(t, path); len(s.Runs) != 1 || s.Blocks[0].Index != 0 {
		t.Fatalf("the first run did not replace the session: %+v", s)
	}
}

// TestDeleteRemovesTheSavedSession: the third answer deletes the file and
// says so.
func TestDeleteRemovesTheSavedSession(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)

	m := promptViewer(t, path, snap, "")
	m = pressKey(m, runeKey('j'))
	m = pressKey(m, runeKey('j'))
	if m.prompt.choices[m.prompt.cursor] != resumeChoiceDelete {
		t.Fatalf("cursor is on %v, want delete", m.prompt.choices[m.prompt.cursor])
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.prompt.open {
		t.Fatal("the prompt stayed open")
	}
	if !strings.Contains(m.flash, "saved session deleted") {
		t.Fatalf("no reaction: %q", m.flash)
	}
	if s, err := session.Load(path, ""); s != nil || err != nil {
		t.Fatalf("the saved session survived: %v %v", s, err)
	}
	// Quitting afterwards must not write it back.
	m = pressKey(m, runeKey('q'))
	if s, _ := session.Load(path, ""); s != nil {
		t.Fatal("quitting wrote the deleted session back")
	}
}

// TestUnreadableSnapshotIsReported: a session that cannot be read at all is
// shown with its reason, and only Start fresh and Delete are on offer.
func TestUnreadableSnapshotIsReported(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snapPath, err := session.Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapPath, []byte("version: [oops\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, loadErr := session.Load(path, "")
	if loadErr == nil {
		t.Fatal("the corrupt snapshot loaded")
	}

	m := promptViewer(t, path, nil, loadErr.Error())
	if !m.prompt.open {
		t.Fatal("no prompt for an unreadable session")
	}
	if len(m.prompt.choices) != 2 || m.prompt.choices[0] != resumeChoiceFresh {
		t.Fatalf("choices = %v, want fresh and delete", m.prompt.choices)
	}
	view := m.View().Content
	if !strings.Contains(view, "Saved session cannot be restored") || !strings.Contains(view, "parse") {
		t.Fatalf("the reason is missing:\n%s", view)
	}
	if strings.Contains(view, "Resume —") {
		t.Fatal("an unrestorable session offers Resume")
	}
}

// TestSnapshotOfAnotherDocumentIsReported: a snapshot that validates against
// no document is refused the same way, without a launcher error.
func TestSnapshotOfAnotherDocumentIsReported(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	other := acceptanceDoc(t)
	foreign, err := session.New(mustLoadDoc(t, other).Doc, "")
	if err != nil {
		t.Fatal(err)
	}

	m := promptViewer(t, path, foreign, "")
	if m.prompt.snap != nil || !m.prompt.open {
		t.Fatalf("prompt = %+v, want an unusable session", m.prompt)
	}
	if len(m.prompt.choices) != 2 {
		t.Fatalf("choices = %v, want fresh and delete", m.prompt.choices)
	}
	if !strings.Contains(m.View().Content, "another document") {
		t.Fatalf("the reason is missing:\n%s", m.View().Content)
	}
}

// TestPromptOwnsEveryKey: while it is open nothing behind it acts — no
// reload, no block selection, no copy — and quitting saves nothing.
func TestPromptOwnsEveryKey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)
	snapPath, err := session.Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatal(err)
	}

	m := promptViewer(t, path, snap, "")
	for _, key := range []tea.KeyMsg{runeKey('r'), runeKey('`'), runeKey('c'), runeKey('u'), runeKey('t'), runeKey(',')} {
		m = pressKey(m, key)
		if !m.prompt.open {
			t.Fatalf("%v closed the prompt", key)
		}
	}
	if m.blockSel != -1 {
		t.Fatalf("a key reached block selection: %d", m.blockSel)
	}
	if m.settings.open {
		t.Fatal("a key opened settings")
	}
	if m.inlineActive() {
		t.Fatal("a key started a run")
	}
	if len(m.inline) != 0 {
		t.Fatalf("a key restored blocks: %v", m.inline)
	}

	// A mouse press is swallowed too.
	mm, _ := m.Update(tea.MouseClickMsg{X: 10, Y: 10, Button: tea.MouseLeft})
	m = mm.(Model)
	if m.sel.set {
		t.Fatal("a click selected text under the prompt")
	}

	// Quitting with the prompt open writes nothing.
	_, cmd := m.Update(runeKey('q'))
	if cmd == nil {
		t.Fatal("q did not quit")
	}
	after, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("quitting with the prompt open rewrote the saved session")
	}
}

// TestPromptCursorStaysInRange: moving up and down never leaves the answers.
func TestPromptCursorStaysInRange(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	m := promptViewer(t, path, savedSessionFor(t, path), "")
	for i := 0; i < 5; i++ {
		m = pressKey(m, runeKey('j'))
	}
	if m.prompt.cursor != 2 {
		t.Fatalf("cursor = %d, want the last answer", m.prompt.cursor)
	}
	for i := 0; i < 5; i++ {
		m = pressKey(m, runeKey('k'))
	}
	if m.prompt.cursor != 0 {
		t.Fatalf("cursor = %d, want the first answer", m.prompt.cursor)
	}
}

// TestPromptOnANarrowTerminal: the box shrinks with the terminal instead of
// spilling out of it.
func TestPromptOnANarrowTerminal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	m := New(mustLoadDoc(t, path), nil).WithResumePrompt(savedSessionFor(t, path), "")
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	m = mm.(Model)
	view := m.View().Content
	if !strings.Contains(view, "Saved session") {
		t.Fatalf("the prompt is missing:\n%s", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(line); w > 40 {
			t.Fatalf("a row is %d cells wide:\n%q", w, line)
		}
	}
}

// TestPromptWithSavingOff: --no-session still asks, and resuming still
// works; nothing is written.
func TestPromptWithSavingOff(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)

	m := New(mustLoadDoc(t, path), nil).
		WithResumePrompt(snap, "").
		WithoutSessionSaving()
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = pressKey(mm.(Model), tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.prompt.open {
		t.Fatal("the prompt stayed open")
	}
	if st := m.inline[0]; st == nil || !st.done {
		t.Fatalf("resuming with saving off restored nothing: %+v", m.inline[0])
	}
	m = runBlockAt(t, m, 0)
	m.shutdownInline()
	m.saveSession()
	if m.SessionSaved() {
		t.Fatal("a save was reported with saving off")
	}
	if s, err := session.Load(path, ""); s == nil || err != nil {
		t.Fatalf("the saved session was touched: %v %v", s, err)
	}
}

// TestPromptKeepsEveryAnswerOnShortTerminals: when the terminal is short the
// details and hints give way, never the answers.
func TestPromptKeepsEveryAnswerOnShortTerminals(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)
	for _, tc := range []struct {
		height              int
		details, hint, head bool
	}{
		{30, true, true, true},
		{11, true, true, true},
		{9, false, true, true},
		{6, false, true, true},
		{5, false, true, true},
		{4, false, false, true},
	} {
		m := New(mustLoadDoc(t, path), nil).WithResumePrompt(snap, "")
		mm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: tc.height})
		view := ansi.Strip(mm.(Model).View().Content)
		if n := len(strings.Split(view, "\n")); n != tc.height {
			t.Errorf("h=%d: view has %d rows", tc.height, n)
		}
		for _, want := range []string{"Resume —", "Start fresh —", "Delete saved session"} {
			if !strings.Contains(view, want) {
				t.Errorf("h=%d: answer %q is missing:\n%s", tc.height, want, view)
			}
		}
		for what, got := range map[string]bool{
			"details": strings.Contains(view, "block(s) with output"),
			"hint":    strings.Contains(view, "esc start fresh ·") || strings.Contains(view, "j/k move"),
			"title":   strings.Contains(view, "Saved session found"),
		} {
			want := map[string]bool{"details": tc.details, "hint": tc.hint, "title": tc.head}[what]
			if got != want {
				t.Errorf("h=%d: %s shown = %v, want %v", tc.height, what, got, want)
			}
		}
	}
}

// TestResumeKeepsLaunchNotices: the state file's notice is still in the
// footer after the summary is added.
func TestResumeKeepsLaunchNotices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)

	m := New(mustLoadDoc(t, path), nil).
		AddNotice("continuing from runs/today.env").
		WithResumePrompt(snap, "")
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = mm.(Model)
	if !strings.Contains(m.flash, "continuing from runs/today.env") {
		t.Fatalf("the notice vanished while the prompt was open: %q", m.flash)
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, want := range []string{"continuing from runs/today.env", "session resumed"} {
		if !strings.Contains(m.flash, want) {
			t.Errorf("flash %q is missing %q", m.flash, want)
		}
	}
}

// TestPromptShowsTheReasonWithoutTheHint: the prompt already offers Delete,
// so the recovery advice from the error is left out, and long paths wrap at
// slashes instead of in the middle of a name.
func TestPromptShowsTheReasonWithoutTheHint(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snapPath, err := session.Path(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(snapPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapPath, []byte("version: [oops\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, loadErr := session.Load(path, "")
	m := New(mustLoadDoc(t, path), nil).WithResumePrompt(nil, session.Cause(loadErr))
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	view := ansi.Strip(mm.(Model).View().Content)

	if strings.Contains(view, "choose Delete saved session,") || strings.Contains(view, "or remove") {
		t.Fatalf("the recovery hint is repeated inside the prompt:\n%s", view)
	}
	if !strings.Contains(view, "parse") {
		t.Fatalf("the reason is missing:\n%s", view)
	}

	// A snapshot that fails Plan gets the short reason too.
	foreign, _ := session.New(mustLoadDoc(t, acceptanceDoc(t)).Doc, "")
	m = New(mustLoadDoc(t, path), nil).WithResumePrompt(foreign, "")
	if strings.Contains(m.prompt.reason, "Delete saved session") {
		t.Fatalf("reason carries the hint: %q", m.prompt.reason)
	}
}

// TestDeleteKeepsLaunchNotices: like Resume, Delete adds to the footer
// instead of replacing the state file's notice.
func TestDeleteKeepsLaunchNotices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)

	m := New(mustLoadDoc(t, path), nil).
		AddNotice("continuing from runs/today.env").
		WithResumePrompt(snap, "")
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = mm.(Model)
	m = pressKey(m, runeKey('j'))
	m = pressKey(m, runeKey('j'))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, want := range []string{"continuing from runs/today.env", "saved session deleted"} {
		if !strings.Contains(m.flash, want) {
			t.Errorf("flash %q is missing %q", m.flash, want)
		}
	}
}

// TestStartFreshKeepsLaunchNotices: the third answer leaves them alone too.
func TestStartFreshKeepsLaunchNotices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)
	m := New(mustLoadDoc(t, path), nil).
		AddNotice("continuing from runs/today.env").
		WithResumePrompt(snap, "")
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = pressKey(mm.(Model), tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.flash != "continuing from runs/today.env" {
		t.Fatalf("flash = %q", m.flash)
	}
}

// TestAnswerComesBeforeLaunchNotices: the footer cuts long text at the end,
// so the outcome of Resume and Delete leads and the notices follow.
func TestAnswerComesBeforeLaunchNotices(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)
	for _, tc := range []struct {
		name  string
		keys  []tea.KeyMsg
		lead  string
		after string
	}{
		{"resume", []tea.KeyMsg{tea.KeyPressMsg{Code: tea.KeyEnter}}, "session resumed", "continuing from runs/today.env"},
		{"delete", []tea.KeyMsg{runeKey('j'), runeKey('j'), tea.KeyPressMsg{Code: tea.KeyEnter}}, "saved session deleted", "continuing from runs/today.env"},
	} {
		m := New(mustLoadDoc(t, path), nil).
			AddNotice("continuing from runs/today.env").
			WithResumePrompt(snap, "")
		mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m = mm.(Model)
		for _, k := range tc.keys {
			m = pressKey(m, k)
		}
		if !strings.HasPrefix(m.flash, tc.lead) || !strings.HasSuffix(m.flash, tc.after) {
			t.Errorf("%s: flash = %q, want %q first and %q last", tc.name, m.flash, tc.lead, tc.after)
		}
		// On a narrow footer the cut falls on the notice, not the outcome.
		if cut := ansi.Truncate(m.flash, len(tc.lead)+2, ""); !strings.HasPrefix(cut, tc.lead) {
			t.Errorf("%s: a narrow footer would lose the outcome: %q", tc.name, cut)
		}
	}
}

// TestWithResumedSessionRestoresWithoutAsking: `exmd resume` chose the
// session, so the viewer comes up restored and shows no prompt.
func TestWithResumedSessionRestoresWithoutAsking(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := acceptanceDoc(t)
	snap := savedSessionFor(t, path)

	m := New(mustLoadDoc(t, path), nil).WithResumedSession(snap)
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = mm.(Model)
	if m.prompt.open {
		t.Fatal("a prompt appeared for a session that was already chosen")
	}
	if st := m.inline[0]; st == nil || !st.done {
		t.Fatalf("nothing was restored: %+v", m.inline[0])
	}
	if !strings.Contains(m.flash, "session resumed") {
		t.Fatalf("flash = %q", m.flash)
	}
	if !m.sessionStarted {
		t.Fatal("a restored session does not save from here on")
	}
}
