package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/theme"
)

// spawnRun executes a command (a run's batch, or a single listener) in
// its own goroutine and forwards every message it produces, dropping
// spinner ticks. It lets several runs stay in flight at once, like the
// live program's concurrent message loop.
func spawnRun(cmd tea.Cmd, msgs chan<- tea.Msg) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				spawnRun(c, msgs)
			}
			return
		}
		if msg == nil {
			return
		}
		if _, tick := msg.(spinTickMsg); tick {
			return
		}
		msgs <- msg
	}()
}

// driveUntil feeds messages into the model until done reports true.
func driveUntil(t *testing.T, m Model, msgs chan tea.Msg, done func(Model) bool) Model {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for !done(m) {
		select {
		case msg := <-msgs:
			nm, cmd := m.Update(msg)
			m = nm.(Model)
			spawnRun(cmd, msgs)
		case <-deadline:
			t.Fatal("timed out waiting for the runs to finish")
		}
	}
	return m
}

// startRun presses Enter on the selected block and spawns its commands.
func startRun(t *testing.T, m Model, msgs chan tea.Msg) Model {
	t.Helper()
	mm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = mm.(Model)
	if cmd == nil {
		t.Fatal("enter did not start a run")
	}
	spawnRun(cmd, msgs)
	return m
}

func writeMarkerDoc(t *testing.T, dir, name, src string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// waitBlock is a bash block that echoes its start line and then waits
// for a marker file, so tests control exactly when it finishes.
func waitBlock(marker, start, done string) string {
	return "echo " + start + "\n" +
		"while [ ! -f '" + marker + "' ]; do sleep 0.05; done\n" +
		"echo " + done + "\n"
}

func markerDoc(t *testing.T, dir string) (path, aGo, bGo string) {
	t.Helper()
	aGo = filepath.Join(dir, "a-go")
	bGo = filepath.Join(dir, "b-go")
	src := "# Parallel\n\n```bash exec\n" + waitBlock(aGo, "a-start", "a-done") + "```\n\n" +
		"```bash exec\n" + waitBlock(bGo, "b-start", "b-done") + "```\n"
	return writeMarkerDoc(t, dir, "doc.md", src), aGo, bGo
}

// TestParallelRunsOverlap: with multiple runs allowed, two blocks run at
// the same time, finish independently, and each keeps its own output.
func TestParallelRunsOverlap(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	path, aGo, bGo := markerDoc(t, dir)

	m := newViewerFromDoc(t, 120, 40, path, nil)
	m.allowParallelRuns = true
	defer m.shutdownInline()
	msgs := make(chan tea.Msg, 64)

	m.blockSel = 0
	m = startRun(t, m, msgs)
	if !m.blockActive(0) {
		t.Fatal("block 0 is not running")
	}

	mm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = mm.(Model)
	m = startRun(t, m, msgs)
	if !m.blockActive(0) || !m.blockActive(1) {
		t.Fatalf("want both blocks running, got 0:%v 1:%v", m.blockActive(0), m.blockActive(1))
	}
	if m.inline[0].session == nil || m.inline[1].session == nil ||
		m.inline[0].session == m.inline[1].session {
		t.Fatal("each run must own a distinct session")
	}

	// Releasing only A's marker finishes A while B keeps running.
	if err := os.WriteFile(aGo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = driveUntil(t, m, msgs, func(m Model) bool {
		st := m.inline[0]
		return st != nil && st.done
	})
	if !m.blockActive(1) {
		t.Fatal("block 1 finished when only A's marker was released")
	}
	if got := strings.Join(m.inline[0].lines, "\n"); !strings.Contains(got, "a-done") {
		t.Fatalf("block 0 output = %q, want a-done", got)
	}

	if err := os.WriteFile(bGo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = driveUntil(t, m, msgs, func(m Model) bool {
		st := m.inline[1]
		return st != nil && st.done
	})
	if got := strings.Join(m.contentLines(), "\n"); !strings.Contains(got, "a-done") || !strings.Contains(got, "b-done") {
		t.Fatalf("both outputs should stay spliced in:\n%s", ansi.Strip(got))
	}
	if m.inline[0].session != nil || m.inline[1].session != nil {
		t.Fatal("finished runs must close and detach their sessions")
	}
}

// TestSingleRunModeRefusesSecondBlock pins today's behaviour when the
// toggle is off: Enter on another block does nothing while one runs.
func TestSingleRunModeRefusesSecondBlock(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	path, aGo, _ := markerDoc(t, dir)

	m := newViewerFromDoc(t, 120, 40, path, nil)
	m.allowParallelRuns = false
	defer m.shutdownInline()
	msgs := make(chan tea.Msg, 64)

	m.blockSel = 0
	m = startRun(t, m, msgs)

	mm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = mm.(Model)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("second run started while the first was still running")
	}
	if m.blockActive(1) {
		t.Fatal("block 1 became active in single-run mode")
	}

	if err := os.WriteFile(aGo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = driveUntil(t, m, msgs, func(m Model) bool {
		st := m.inline[0]
		return st != nil && st.done
	})
}

// TestParallelVarsSnapshotAndMerge: blocks launched together snapshot
// the same starting variables; each harvest merges back as a delta, so
// neither loses the other's exports, and the next block sees both.
func TestParallelVarsSnapshotAndMerge(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	aGo := filepath.Join(dir, "a-go")
	src := "# Vars\n\n```bash exec\n" +
		waitBlock(aGo, "a-start", "a-done") +
		"export X=from-a\n```\n\n" +
		"```bash exec\n" +
		"echo \"b-x=[$X]\"\n" +
		"export Y=from-b\n" +
		"echo b-done\n```\n\n" +
		"```bash exec\n" +
		"echo \"c-x=[$X] y=[$Y]\"\n```\n"
	path := writeMarkerDoc(t, dir, "doc.md", src)

	m := newViewerFromDoc(t, 120, 40, path, nil)
	m, statePath := withState(t, m, "X=\nY=\n")
	m.allowParallelRuns = true
	defer m.shutdownInline()
	msgs := make(chan tea.Msg, 64)

	m.blockSel = 0
	m = startRun(t, m, msgs)
	mm, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = mm.(Model)
	m = startRun(t, m, msgs)

	// B runs to completion while A is still waiting: B launched with
	// X empty, so it cannot see A's export.
	m = driveUntil(t, m, msgs, func(m Model) bool {
		st := m.inline[1]
		return st != nil && st.done
	})
	if got := strings.Join(m.inline[1].lines, "\n"); !strings.Contains(got, "b-x=[]") {
		t.Fatalf("block B output = %q, want b-x=[] (snapshot at launch)", got)
	}
	if !m.blockActive(0) {
		t.Fatal("block A stopped when B finished")
	}
	if m.vars["Y"] != "from-b" {
		t.Fatalf("B's export was not merged back: vars = %v", m.vars)
	}

	if err := os.WriteFile(aGo, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = driveUntil(t, m, msgs, func(m Model) bool {
		st := m.inline[0]
		return st != nil && st.done
	})
	if m.vars["X"] != "from-a" || m.vars["Y"] != "from-b" {
		t.Fatalf("merged vars = %v, want both exports (delta merge must not clobber Y)", m.vars)
	}
	if got := readFile(t, statePath); !strings.Contains(got, "X=from-a") || !strings.Contains(got, "Y=from-b") {
		t.Fatalf("state file = %q, want both exports written back", got)
	}

	// Out-of-order completion (B before A) still snapshots cleanly:
	// restore derives the cursor from the set of finished runs.
	snap, err := session.Load(path, statePath)
	if err != nil || snap == nil {
		t.Fatalf("no snapshot saved: %v", err)
	}
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := snap.Plan(res.Doc)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Next != 2 {
		t.Fatalf("restore cursor = %d, want 2 (blocks 0 and 1 ran, in either order)", plan.Next)
	}

	// The next block, launched after both finished, sees both exports.
	mm, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = mm.(Model)
	if m.blockSel != 2 {
		t.Fatalf("blockSel = %d, want 2", m.blockSel)
	}
	mm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pump(t, mm.(Model), cmd)
	if got := strings.Join(m.inline[2].lines, "\n"); !strings.Contains(got, "c-x=[from-a] y=[from-b]") {
		t.Fatalf("block C output = %q, want both exports", got)
	}
}

// TestCanRunBlockMatrix pins the launch guards in both modes.
func TestCanRunBlockMatrix(t *testing.T) {
	m := newViewer(t, 120, 40)
	if !m.canRunBlock(0) {
		t.Fatal("nothing running: block 0 must be runnable")
	}
	m.stateFor(0).active = true
	if m.canRunBlock(0) {
		t.Fatal("a running block must not run a second copy of itself")
	}
	if m.canRunBlock(1) {
		t.Fatal("single-run mode: no second block while one runs")
	}
	m.allowParallelRuns = true
	if !m.canRunBlock(1) {
		t.Fatal("parallel mode: another block must be runnable")
	}
	if m.canRunBlock(0) {
		t.Fatal("parallel mode: still no second copy of the running block")
	}
	if m.canRunBlock(-1) || m.canRunBlock(999) {
		t.Fatal("out-of-range blocks must never be runnable")
	}
}

// TestEscapeStopsOnlySelectedWhenParallel: with multiple runs allowed,
// Esc cancels just the selected block; with the selected block idle it
// leaves block mode and the other run keeps going.
func TestEscapeStopsOnlySelectedWhenParallel(t *testing.T) {
	m := newViewer(t, 120, 40)
	m.allowParallelRuns = true
	cancelled := map[int]int{}
	for i := 0; i < 2; i++ {
		st := m.stateFor(i)
		st.active = true
		st.cancel = func() {}
	}
	m.inline[0].cancel = func() { cancelled[0]++ }
	m.inline[1].cancel = func() { cancelled[1]++ }
	m.blockSel = 1

	mm, _ := m.Update(escKey())
	m = mm.(Model)
	if cancelled[1] != 1 || cancelled[0] != 0 {
		t.Fatalf("cancelled = %v, want only the selected block stopped", cancelled)
	}
	if m.blockSel != 1 {
		t.Fatalf("blockSel = %d, want the stopped block to stay selected", m.blockSel)
	}

	// Selected block idle, other still running: Esc leaves block mode
	// without touching the other run.
	m.inline[1].active = false
	m.blockSel = 0
	m.inline[0].active = false
	m.inline[1].active = true
	mm, _ = m.Update(escKey())
	m = mm.(Model)
	if cancelled[1] != 1 {
		t.Fatalf("non-selected run was cancelled: %v", cancelled)
	}
	if m.blockSel != -1 {
		t.Fatalf("blockSel = %d, want -1 after Esc with the selected block idle", m.blockSel)
	}
}

// TestEscapeStopsRunningBlockInSingleMode: with the toggle off, Esc
// stops the running block even when another block is selected.
func TestEscapeStopsRunningBlockInSingleMode(t *testing.T) {
	m := newViewer(t, 120, 40)
	m.allowParallelRuns = false
	cancelled := 0
	st := m.stateFor(0)
	st.active = true
	st.cancel = func() { cancelled++ }
	m.blockSel = 1

	mm, _ := m.Update(escKey())
	m = mm.(Model)
	if cancelled != 1 {
		t.Fatalf("the running block was not stopped: cancelled = %d", cancelled)
	}
	if m.blockSel != 1 {
		t.Fatalf("blockSel = %d, want the selection to stay put", m.blockSel)
	}
}

// TestParallelFooterHints: in parallel mode the block hints stay while
// runs are in flight, and Esc is labelled for what it will do.
func TestParallelFooterHints(t *testing.T) {
	m := newViewer(t, 120, 40)
	m.allowParallelRuns = true
	m.stateFor(0).active = true

	m.blockSel = 0
	if h := m.keyHints(); !strings.Contains(h, "j/k blocks") || !strings.Contains(h, "esc stop") {
		t.Fatalf("hints with the running block selected = %q, want block hints and esc stop", h)
	}
	m.blockSel = 1
	if h := m.keyHints(); !strings.Contains(h, "j/k blocks") || !strings.Contains(h, "esc back") {
		t.Fatalf("hints with an idle block selected = %q, want block hints and esc back", h)
	}

	m.allowParallelRuns = false
	m.blockSel = 0
	if h := m.keyHints(); h != "esc stop · q quit" {
		t.Fatalf("single-run running hints = %q, want today's footer", h)
	}
}

// TestObserveVarsDeltaMergesConcurrentExports exercises the merge
// directly: deltas apply onto current variables, a launch snapshot
// changes nothing, and the last finisher wins a shared name.
func TestObserveVarsDeltaMergesConcurrentExports(t *testing.T) {
	m := newViewerFromDoc(t, 120, 40, "testdata/sleep.md", map[string]string{"X": "0", "Y": "0"})
	base := map[string]string{"X": "0", "Y": "0"}

	m.observeVarsDelta(1, base, map[string]string{"X": "a", "Y": "0"})
	if m.vars["X"] != "a" || m.vars["Y"] != "0" {
		t.Fatalf("after A: vars = %v", m.vars)
	}
	// B launched from the same base: its snapshot still has the old X,
	// which must not clobber A's export.
	m.observeVarsDelta(2, base, map[string]string{"X": "0", "Y": "b"})
	if m.vars["X"] != "a" || m.vars["Y"] != "b" {
		t.Fatalf("after B: vars = %v, want both exports", m.vars)
	}
	// The initial snapshot equals the base: applying it changes nothing.
	m.observeVarsDelta(1, base, map[string]string{"X": "0", "Y": "0"})
	if m.vars["X"] != "a" || m.vars["Y"] != "b" {
		t.Fatalf("after launch snapshot: vars = %v", m.vars)
	}
	// Same name from two runs: last to finish wins.
	m.observeVarsDelta(2, base, map[string]string{"X": "last", "Y": "b"})
	if m.vars["X"] != "last" {
		t.Fatalf("after conflict: vars = %v, want last finisher to win", m.vars)
	}
}

// TestToggleParallelOffMidFlight: turning the toggle off lets running
// blocks continue but refuses new ones until they drain.
func TestToggleParallelOffMidFlight(t *testing.T) {
	defer SetTheme(theme.Dark)
	read := settingsConfig(t, nil)
	m := newViewer(t, 120, 40)
	m.allowParallelRuns = true
	m.stateFor(0).active = true

	m.toggleParallelRuns()
	if m.allowParallelRuns || read().ParallelRunsEnabled() {
		t.Fatal("toggle did not switch multiple runs off")
	}
	if !m.blockActive(0) {
		t.Fatal("toggling off must not stop the running block")
	}
	if m.canRunBlock(1) {
		t.Fatal("new runs must be refused while one is still running")
	}
	m.stateFor(0).active = false
	if !m.canRunBlock(1) {
		t.Fatal("new runs must be allowed again once nothing is running")
	}

	m.toggleParallelRuns()
	if !m.allowParallelRuns || !read().ParallelRunsEnabled() {
		t.Fatal("second toggle did not switch multiple runs back on")
	}
	if c := read(); c.AllowParallelRuns == nil || !*c.AllowParallelRuns {
		t.Fatalf("saved value should be an explicit true: %+v", c)
	}
}

// parallelRow opens settings and moves to the Multiple runs row.
func parallelRow(t *testing.T, m Model) Model {
	t.Helper()
	for i := 0; i < 3; i++ {
		m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if m.settings.menuRow != menuRowParallel {
		t.Fatalf("menuRow = %d, want the multiple-runs row", m.settings.menuRow)
	}
	return m
}

func TestSettingsParallelToggleSavesAndApplies(t *testing.T) {
	defer SetTheme(theme.Dark)
	read := settingsConfig(t, nil)
	m := parallelRow(t, openSettings(t))

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.settings.page != settingsMenu || !m.settings.open {
		t.Fatal("toggling must keep the menu open")
	}
	if !m.allowParallelRuns || !read().ParallelRunsEnabled() {
		t.Fatal("multiple runs were not switched on and saved")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Multiple runs: on") {
		t.Fatal("the row does not show on")
	}
	if !strings.Contains(m.flash, "on") || strings.Contains(m.flash, "next time") {
		t.Fatalf("flash = %q: the change applies at once", m.flash)
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.allowParallelRuns || read().ParallelRunsEnabled() {
		t.Fatal("a second toggle did not turn multiple runs off")
	}
	if c := read(); c.AllowParallelRuns == nil || *c.AllowParallelRuns {
		t.Fatalf("the saved value should be an explicit false: %+v", c)
	}
}

func TestSettingsParallelToggleKeepsOtherPreferences(t *testing.T) {
	defer SetTheme(theme.Dark)
	off, on := false, true
	read := settingsConfig(t, &config.Config{Theme: "nord", SaveSessions: &off, WrapOutput: &on})
	m := parallelRow(t, openSettings(t))
	if !strings.Contains(ansi.Strip(m.View().Content), "Multiple runs: off") {
		t.Fatal("the row should start off")
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	c := read()
	if c.Theme != "nord" || c.SessionsEnabled() || !c.WrapOutputEnabled() || !c.ParallelRunsEnabled() {
		t.Fatalf("config after toggle = %+v; want nord, sessions off, wrap on, multiple on", c)
	}
}

func TestSettingsParallelReflectsSavedPreference(t *testing.T) {
	defer SetTheme(theme.Dark)
	on := true
	settingsConfig(t, &config.Config{AllowParallelRuns: &on})
	m := openSettings(t)
	if !m.allowParallelRuns {
		t.Fatal("the viewer ignored the saved multiple-runs preference")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Multiple runs: on") {
		t.Fatal("the panel ignores the saved preference")
	}
}

func TestSettingsParallelToggleSaveFailure(t *testing.T) {
	defer SetTheme(theme.Dark)
	old := saveConfig
	defer func() { saveConfig = old }()
	saveConfig = func(config.Config) error { return errors.New("disk full") }
	settingsConfig(t, nil)

	m := parallelRow(t, openSettings(t))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(m.flash, "not saved") || !strings.Contains(m.flash, "disk full") {
		t.Fatalf("flash = %q, want a save warning", m.flash)
	}
	if !m.allowParallelRuns || !strings.Contains(ansi.Strip(m.View().Content), "Multiple runs: on") {
		t.Fatal("the choice should still apply for this session")
	}
}

func TestSettingsParallelFooterHints(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := parallelRow(t, openSettings(t))
	if got := m.settingsFooterText(); got != "↑↓ move · enter toggle · esc close" {
		t.Fatalf("multiple-runs row hints = %q", got)
	}
}
