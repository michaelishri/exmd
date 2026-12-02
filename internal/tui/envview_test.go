package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/doc"
	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/exec"
	"github.com/michaelishri/exmd/internal/theme"
)

// envViewerWith builds a viewer on the resume fixture, run against a state
// file with GREETING (empty) and TOKEN ("default"), with a startup .env
// report. sets are --set values.
func envViewerWith(t *testing.T, report EnvReport, sets map[string]string, w, h int) Model {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	res, err := doc.Load(resumeFixture)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := withState(t, New(res, sets), resumeState)
	mm, _ := m.WithEnvReport(report).Update(tea.WindowSizeMsg{Width: w, Height: h})
	return mm.(Model)
}

func sampleReport() EnvReport {
	return EnvReport{Source: ".env", Entries: []dotenv.Report{
		{Name: "API_KEY", Value: "abc123-secret", Status: dotenv.StatusLoaded},
		{Name: "REGION", Value: "eu-west-1", Status: dotenv.StatusOverrides},
		{Name: "TOKEN", Value: "file-token", Status: dotenv.StatusLoaded},
		{Name: "PATH", Value: "/evil/bin", Status: dotenv.StatusBlocked},
	}}
}

var (
	keyDown = tea.KeyPressMsg{Code: tea.KeyDown}
	keyUp   = tea.KeyPressMsg{Code: tea.KeyUp}
	keyEnt  = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyTab  = tea.KeyPressMsg{Code: tea.KeyTab}
	keyEsc  = tea.KeyPressMsg{Code: tea.KeyEsc}
)

// gotoEnvPage opens settings and enters the Environment row.
func gotoEnvPage(m Model) Model {
	m = pressKey(m, runeKey(','))
	return pressKey(m, keyEnt)
}

func screen(m Model) string { return ansi.Strip(m.View().Content) }

func TestEnvironmentRowOpensThePage(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := envViewerWith(t, sampleReport(), nil, 120, 40)
	m = pressKey(m, runeKey(','))
	if !strings.Contains(screen(m), "Environment") {
		t.Fatal("the menu has no Environment row")
	}
	if m.settings.menuRow != menuRowEnv {
		t.Fatalf("row = %d, want Environment", m.settings.menuRow)
	}
	if got := m.settingsFooterText(); got != "↑↓ move · enter open · esc close" {
		t.Errorf("menu hint on the Environment row = %q", got)
	}
	m = pressKey(m, keyEnt)
	if m.settings.page != settingsEnvPage {
		t.Fatalf("page = %v", m.settings.page)
	}
	if !strings.Contains(screen(m), "Settings / Environment") {
		t.Fatal("page title missing")
	}
}

func TestEnvValuesAreHiddenByDefaultAndToggle(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))

	view := screen(m)
	for _, secret := range []string{"abc123-secret", "eu-west-1", "file-token", "/evil/bin"} {
		if strings.Contains(view, secret) {
			t.Fatalf("%q is visible before the reader asked for values", secret)
		}
	}
	if n := strings.Count(view, hiddenValue); n < 4 {
		t.Fatalf("expected a mask per .env value, got %d", n)
	}
	if !strings.Contains(view, "(hidden — press s to show)") {
		t.Error("the detail area should say how to reveal the selected value")
	}
	if !strings.Contains(m.settingsFooterText(), "s show") {
		t.Errorf("footer = %q", m.settingsFooterText())
	}

	m = pressKey(m, runeKey('s'))
	view = screen(m)
	for _, secret := range []string{"abc123-secret", "eu-west-1", "file-token", "/evil/bin"} {
		if !strings.Contains(view, secret) {
			t.Errorf("%q should be visible after s", secret)
		}
	}
	if strings.Contains(view, hiddenValue) {
		t.Error("a mask is still showing after s")
	}
	if !strings.Contains(m.settingsFooterText(), "s hide") {
		t.Errorf("footer = %q", m.settingsFooterText())
	}

	m = pressKey(m, runeKey('s'))
	if strings.Contains(screen(m), "abc123-secret") {
		t.Error("s again should hide the values")
	}
}

func TestEnvValuesHideAgainWhenPanelReopens(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))
	m = pressKey(m, runeKey('s'))
	m = pressKey(m, keyEsc)
	m = gotoEnvPage(m)
	if strings.Contains(screen(m), "abc123-secret") {
		t.Fatal("values stayed visible across a close and reopen")
	}

	m = pressKey(m, runeKey('s'))
	m = pressKey(m, keyTab) // back to the menu
	m = pressKey(m, keyEnt) // the menu is on the Environment row again
	if m.settings.page != settingsEnvPage {
		t.Fatalf("page = %v", m.settings.page)
	}
	if strings.Contains(screen(m), "abc123-secret") {
		t.Fatal("values stayed visible after leaving the page")
	}
}

func TestEnvStatusLabels(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))
	rows := m.envRows()
	got := map[string]string{}
	for _, r := range rows {
		if r.kind == envRowVar && r.secret {
			got[r.name] = r.label
		}
	}
	want := map[string]string{
		"API_KEY": "loaded",
		"REGION":  "overrides shell",
		"TOKEN":   "state wins", // a variable of the state file
		"PATH":    "ignored",
	}
	for name, label := range want {
		if got[name] != label {
			t.Errorf("%s: label = %q, want %q", name, got[name], label)
		}
	}
	view := screen(m)
	for _, label := range []string{"loaded", "overrides shell", "state wins", "ignored"} {
		if !strings.Contains(view, label) {
			t.Errorf("the view is missing %q", label)
		}
	}
}

// A variable of the state file beats the .env file, so the file's entry reads
// "state wins" even when it also replaced a shell value.
func TestStateVariableOverridesTheEnvFileEntry(t *testing.T) {
	defer SetTheme(theme.Dark)
	r := EnvReport{Source: ".env", Entries: []dotenv.Report{{Name: "TOKEN", Value: "x", Status: dotenv.StatusOverrides}}}
	m := gotoEnvPage(envViewerWith(t, r, nil, 120, 40))
	for _, row := range m.envRows() {
		if row.kind == envRowVar && row.secret && row.label != "state wins" {
			t.Errorf("label = %q, want state wins", row.label)
		}
	}
}

func TestEnvStateSectionShowsOrigins(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := envViewerWith(t, sampleReport(), map[string]string{"TOKEN": "from-flag"}, 120, 40)
	m = runBlockAt(t, m, 0)
	m = gotoEnvPage(m)

	got := map[string][2]string{}
	for _, r := range m.envRows() {
		if r.kind == envRowVar && !r.secret {
			got[r.name] = [2]string{m.envValueText(r), r.label}
		}
	}
	if got["GREETING"] != [2]string{"hello from one", "block 1"} {
		t.Errorf("GREETING = %v", got["GREETING"])
	}
	if got["TOKEN"] != [2]string{"from-flag", "--set"} {
		t.Errorf("TOKEN = %v", got["TOKEN"])
	}
	view := screen(m)
	for _, want := range []string{"State: ", "run.env", "GREETING", "hello from one", "block 1", "--set"} {
		if !strings.Contains(view, want) {
			t.Errorf("the view is missing %q", want)
		}
	}
}

func TestEnvStateSectionShowsEmptyAndStartingValues(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, EnvReport{Note: "turned off by --no-env-file"}, nil, 120, 40))
	got := map[string][2]string{}
	for _, r := range m.envRows() {
		if r.kind == envRowVar {
			got[r.name] = [2]string{m.envValueText(r), r.label}
		}
	}
	if got["GREETING"] != [2]string{"(empty)", "state file"} {
		t.Errorf("GREETING = %v", got["GREETING"])
	}
	if got["TOKEN"] != [2]string{"default", "state file"} {
		t.Errorf("TOKEN = %v", got["TOKEN"])
	}
}

// State values are shown plainly: secrets belong in .env, not in a state file.
func TestStateValuesAreNotHidden(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, EnvReport{}, nil, 120, 40))
	if !strings.Contains(screen(m), "default") || strings.Contains(screen(m), hiddenValue) {
		t.Errorf("state values should be visible without s:\n%s", screen(m))
	}
	for _, r := range m.envRows() {
		if r.kind == envRowVar && r.secret {
			t.Errorf("%s is treated as a secret", r.name)
		}
	}
}

// TestEnvPageFollowsEventsWhileOpen: the page is a live view, so a block that
// finishes while it is open updates it without reopening.
func TestEnvPageFollowsEventsWhileOpen(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, EnvReport{}, nil, 120, 40))
	if strings.Contains(screen(m), "live-value") {
		t.Fatal("precondition")
	}
	next, _ := m.Update(inlineEventMsg{index: 1, evs: []exec.Event{
		{Kind: exec.EventVars, Vars: map[string]string{"TOKEN": "default", "GREETING": "live-value"}},
	}})
	m = next.(Model)
	view := screen(m)
	if !strings.Contains(view, "live-value") || !strings.Contains(view, "block 2") {
		t.Errorf("the open page did not update:\n%s", view)
	}

	next, _ = m.Update(inlineEventMsg{index: 2, evs: []exec.Event{
		{Kind: exec.EventVars, Vars: map[string]string{"TOKEN": "default", "GREETING": ""}},
	}})
	view = screen(next.(Model))
	if strings.Contains(view, "live-value") || !strings.Contains(view, "unset by block 3") {
		t.Errorf("an unset was not shown:\n%s", view)
	}
}

func TestEnvNotes(t *testing.T) {
	defer SetTheme(theme.Dark)
	for _, tc := range []struct {
		name   string
		report EnvReport
		want   string
	}{
		{"no file", EnvReport{Source: ".env", Note: "no .env file in the current directory"}, "no .env file in the current directory"},
		{"flag off", EnvReport{Note: "turned off by --no-env-file"}, "turned off by --no-env-file"},
		{"empty file", EnvReport{Source: ".env", Note: "the file has no variables"}, "the file has no variables"},
	} {
		m := gotoEnvPage(envViewerWith(t, tc.report, nil, 120, 40))
		if !strings.Contains(screen(m), tc.want) {
			t.Errorf("%s: missing %q", tc.name, tc.want)
		}
	}
	m := gotoEnvPage(envViewerWith(t, EnvReport{Source: "prod.env", Entries: sampleReport().Entries}, nil, 120, 40))
	if !strings.Contains(screen(m), "prod.env") {
		t.Error("the header should name the file")
	}
}

// TestEnvNoteWhenPreferenceChangedMidSession: the environment is fixed at
// startup, so the page keeps showing what was loaded and says what changes.
func TestEnvNoteWhenPreferenceChangedMidSession(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := envViewerWith(t, sampleReport(), nil, 120, 40)
	m = pressKey(m, runeKey(','))
	m = pressKey(m, keyDown)
	m = pressKey(m, keyEnt) // turn .env loading off
	m = pressKey(m, keyUp)
	m = pressKey(m, keyEnt)
	view := screen(m)
	if !strings.Contains(view, "now off — applies next launch") {
		t.Errorf("missing the pending-change note:\n%s", view)
	}
	if !strings.Contains(view, hiddenValue) {
		t.Error("the loaded entries should still be listed")
	}

	// Started with the preference off, then turned on.
	off := EnvReport{Note: "turned off in settings", PrefOff: true}
	m = envViewerWith(t, off, nil, 120, 40)
	disabled := false
	if err := config.Save(config.Config{LoadEnvFile: &disabled}); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey(','))
	m = pressKey(m, keyDown)
	m = pressKey(m, keyEnt)
	m = pressKey(m, keyUp)
	m = pressKey(m, keyEnt)
	if !strings.Contains(screen(m), "now on — applies next launch") {
		t.Error("missing the note for turning loading on")
	}

}

func TestEnvValueFormatting(t *testing.T) {
	defer SetTheme(theme.Dark)
	long := strings.Repeat("0123456789", 12)
	r := EnvReport{Source: ".env", Entries: []dotenv.Report{
		{Name: "LONG", Value: long, Status: dotenv.StatusLoaded},
		{Name: "MULTI", Value: "line one\nline two", Status: dotenv.StatusLoaded},
		{Name: "EVIL", Value: "x\x1b]52;c;aGk=\x07y", Status: dotenv.StatusLoaded},
		{Name: "EMPTY", Value: "", Status: dotenv.StatusLoaded},
		{Name: "TABBED", Value: "a\tb", Status: dotenv.StatusLoaded},
	}}
	m := gotoEnvPage(envViewerWith(t, r, nil, 120, 40))

	// Hidden: an empty value still says so, and nothing else leaks.
	view := screen(m)
	if !strings.Contains(view, "(empty)") {
		t.Error("an empty value should read (empty) while hidden")
	}
	if strings.Contains(view, "line one") || strings.Contains(view, "0123456789") {
		t.Error("values leaked while hidden")
	}

	m = pressKey(m, runeKey('s'))
	view = screen(m)
	if !strings.Contains(view, "(empty)") {
		t.Error("an empty value should read (empty) when shown")
	}
	if strings.Contains(view, long) {
		t.Error("a long value must be cut in the list")
	}
	if !strings.Contains(view, "line one⏎line two") {
		t.Error("newlines should show as ⏎ in the list")
	}
	if !strings.Contains(view, "a⇥b") {
		t.Error("tabs should show as ⇥ in the list")
	}
	if strings.Contains(m.View().Content, "\x1b]52") {
		t.Error("an escape sequence from a value reached the terminal")
	}
	if !strings.Contains(view, "x^[]52;c;aGk=^Gy") {
		t.Errorf("control characters should be made visible:\n%s", view)
	}
}

func TestEnvDetailShowsWholeValue(t *testing.T) {
	defer SetTheme(theme.Dark)
	long := strings.Repeat("abcdefghij", 8)
	r := EnvReport{Source: ".env", Entries: []dotenv.Report{{Name: "LONG", Value: long, Status: dotenv.StatusLoaded}}}
	m := gotoEnvPage(envViewerWith(t, r, nil, 120, 40))
	m = pressKey(m, runeKey('s'))
	row, _ := m.envSelected()
	lines := m.envDetailLines(row, 40)
	if strings.Join(lines, "") != long {
		t.Errorf("detail = %q, want the whole value wrapped", lines)
	}
	if len(lines) != 2 {
		t.Errorf("a 80-char value at 40 columns should take 2 lines, got %d", len(lines))
	}

	huge := strings.Repeat("z", 500)
	lines = m.envDetailLines(envRow{value: huge, secret: true}, 40)
	if len(lines) != 3 || !strings.HasSuffix(lines[2], "…") {
		t.Errorf("a huge value should end in an ellipsis after 3 lines: %q", lines)
	}
	lines = m.envDetailLines(envRow{value: "a\nb\nc\nd\ne", secret: true}, 40)
	if len(lines) != 3 {
		t.Errorf("multi-line values are capped at 3 lines: %q", lines)
	}
}

func TestEnvNavigationSkipsHeaders(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))
	var order []string
	for i := 0; i < 12; i++ {
		r, ok := m.envSelected()
		if !ok {
			t.Fatal("nothing selected")
		}
		order = append(order, r.name)
		m = pressKey(m, runeKey('j'))
	}
	want := []string{"API_KEY", "PATH", "REGION", "TOKEN", "GREETING", "TOKEN", "TOKEN", "TOKEN", "TOKEN", "TOKEN", "TOKEN", "TOKEN"}
	for i, name := range want {
		if order[i] != name {
			t.Fatalf("walk = %v, want %v", order, want)
		}
	}
	for i := 0; i < 20; i++ {
		m = pressKey(m, runeKey('k'))
	}
	if r, _ := m.envSelected(); r.name != "API_KEY" {
		t.Errorf("k at the top stays on the first variable, got %s", r.name)
	}
	m = pressKey(m, keyDown)
	m = pressKey(m, keyUp)
	if r, _ := m.envSelected(); r.name != "API_KEY" {
		t.Errorf("arrows should move too, got %s", r.name)
	}
}

func TestEnvSelectedRowIsHighlighted(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))
	rows := m.envRows()
	sel := envSelectable(rows)
	if len(sel) != 6 {
		t.Fatalf("selectable = %d, want 4 .env + 2 state variables", len(sel))
	}
	for _, i := range sel {
		if rows[i].kind != envRowVar {
			t.Fatal("a header was selectable")
		}
	}
}

func TestEnvListScrollsToTheSelection(t *testing.T) {
	defer SetTheme(theme.Dark)
	var entries []dotenv.Report
	for i := 0; i < 40; i++ {
		entries = append(entries, dotenv.Report{Name: fmt.Sprintf("VAR_%02d", i), Value: "v", Status: dotenv.StatusLoaded})
	}
	m := gotoEnvPage(envViewerWith(t, EnvReport{Source: ".env", Entries: entries}, nil, 120, 24))
	if !strings.Contains(screen(m), "VAR_00") {
		t.Fatal("the first variable should be visible at the start")
	}
	for i := 0; i < 30; i++ {
		m = pressKey(m, runeKey('j'))
	}
	view := screen(m)
	if !strings.Contains(view, "VAR_30") {
		t.Errorf("the selected variable scrolled out of view:\n%s", view)
	}
	if strings.Contains(view, "VAR_00") {
		t.Error("the top of the list should have scrolled away")
	}
	for i := 0; i < 40; i++ {
		m = pressKey(m, runeKey('k'))
	}
	if !strings.Contains(screen(m), "VAR_00") {
		t.Error("scrolling back up did not return to the start")
	}
}

func TestEnvCopyUsesTheRealValueWhileHidden(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))

	seq := captureClipboard(t, func() { m = pressCopy(m) })
	if got := clipPayload(t, seq); got != "abc123-secret" {
		t.Errorf("copied %q, want the real value", got)
	}
	if m.flash != "copied API_KEY" {
		t.Errorf("flash = %q", m.flash)
	}
	if strings.Contains(m.flash, "abc123") || strings.Contains(screen(m), "abc123-secret") {
		t.Error("copying must not reveal the value on screen")
	}
	if !m.settings.open || m.settings.page != settingsEnvPage {
		t.Error("copy should leave the page open")
	}
}

func TestEnvCopyEdgeCases(t *testing.T) {
	defer SetTheme(theme.Dark)
	r := EnvReport{Source: ".env", Entries: []dotenv.Report{
		{Name: "EMPTY", Value: "", Status: dotenv.StatusLoaded},
		{Name: "MULTI", Value: "a\nb", Status: dotenv.StatusLoaded},
	}}
	m := gotoEnvPage(envViewerWith(t, r, nil, 120, 40))

	seq := captureClipboard(t, func() { m = pressCopy(m) })
	if seq != "" || !strings.Contains(m.flash, "EMPTY is empty") {
		t.Errorf("empty value: seq %q, flash %q", seq, m.flash)
	}

	m = pressKey(m, runeKey('j'))
	seq = captureClipboard(t, func() { m = pressCopy(m) })
	if got := clipPayload(t, seq); got != "a\nb" {
		t.Errorf("a multi-line value must be copied whole, got %q", got)
	}

	// Walk to GREETING, which is empty in the state file.
	m = pressKey(m, runeKey('j'))
	seq = captureClipboard(t, func() { m = pressCopy(m) })
	if seq != "" || !strings.Contains(m.flash, "GREETING is empty") {
		t.Errorf("empty state value: seq %q, flash %q", seq, m.flash)
	}
}

func TestEnvCopyStateValue(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, EnvReport{}, nil, 120, 40))
	m = pressKey(m, runeKey('j')) // GREETING (empty) -> TOKEN
	seq := captureClipboard(t, func() { m = pressCopy(m) })
	if got := clipPayload(t, seq); got != "default" || m.flash != "copied TOKEN" {
		t.Errorf("copied %q, flash %q", got, m.flash)
	}
}

func TestEnvPageWithNothingToSelect(t *testing.T) {
	defer SetTheme(theme.Dark)
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.md")
	if err := os.WriteFile(path, []byte("# T\n\n```bash exec\necho hi\n```\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	res, err := doc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	mm, _ := New(res, nil).WithEnvReport(EnvReport{Note: "turned off by --no-env-file"}).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := gotoEnvPage(mm.(Model))
	view := screen(m)
	if !strings.Contains(view, "no variables: exports are ignored") || !strings.Contains(view, "turned off by --no-env-file") {
		t.Errorf("missing explanations:\n%s", view)
	}
	for _, key := range []tea.KeyMsg{keyDown, keyUp, runeKey('j'), runeKey('k'), runeKey('s'), runeKey('s'), runeKey('c')} {
		m = pressKey(m, key) // must not panic
	}
	if m.flash != "nothing to copy" {
		t.Errorf("flash = %q", m.flash)
	}
}

func TestEnvPageKeys(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))

	if got := m.settingsFooterText(); got != "↑↓ move · c copy · s show · tab back · esc close" {
		t.Errorf("footer = %q", got)
	}
	if m.keyHints() != m.settingsFooterText() {
		t.Error("the footer and key hints disagree")
	}
	if ansi.StringWidth(m.settingsFooterText())+2 > sidebarCols {
		t.Error("the footer hint does not fit the sidebar")
	}
	if n := strings.Count(screen(m), "s show"); n != 1 {
		t.Errorf("the hint appears %d times", n)
	}

	m = pressKey(m, keyTab)
	if m.settings.page != settingsMenu || m.settings.menuRow != menuRowEnv {
		t.Errorf("tab should return to the menu on the Environment row: page %v row %d", m.settings.page, m.settings.menuRow)
	}
	m = pressKey(m, keyEnt)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.settings.page != settingsMenu {
		t.Error("shift+tab should return to the menu")
	}
	m = pressKey(m, keyEnt)
	m = pressKey(m, keyEsc)
	if m.settings.open {
		t.Error("esc should close the panel")
	}
}

func TestEnvPageOnSmallAndNarrowTerminals(t *testing.T) {
	defer SetTheme(theme.Dark)
	for _, size := range [][2]int{{60, 12}, {60, 20}, {40, 10}, {120, 8}} {
		m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, size[0], size[1]))
		m = pressKey(m, runeKey('s'))
		for i := 0; i < 8; i++ {
			m = pressKey(m, runeKey('j'))
		}
		view := screen(m)
		if !strings.Contains(view, "Environment") {
			t.Errorf("%v: page missing:\n%s", size, view)
		}
	}
}

// TestEnvPageDoesNotChangeTheEnvironmentBlocksSee: it is a read-only view.
func TestEnvPageIsReadOnly(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := envViewerWith(t, sampleReport(), nil, 120, 40).WithHostEnv([]string{"A=1"})
	m = gotoEnvPage(m)
	for _, key := range []tea.KeyMsg{runeKey('s'), keyDown, keyEnt, runeKey('c'), keyTab} {
		m = pressKey(m, key)
	}
	if len(m.hostEnv) != 1 || m.hostEnv[0] != "A=1" {
		t.Errorf("hostEnv = %v", m.hostEnv)
	}
	if m.track.values["TOKEN"] != "default" {
		t.Errorf("variables changed: %v", m.track.values)
	}
}

func envNames(m Model, header string) []string {
	var names []string
	in := false
	for _, r := range m.envRows() {
		switch r.kind {
		case envRowHeader:
			in = r.text == header
		case envRowVar:
			if in {
				names = append(names, r.name)
			}
		}
	}
	return names
}

func TestEnvFileVariablesAreSortedByName(t *testing.T) {
	defer SetTheme(theme.Dark)
	r := EnvReport{Source: ".env", Entries: []dotenv.Report{
		{Name: "ZED", Value: "1", Status: dotenv.StatusLoaded},
		{Name: "alpha", Value: "1", Status: dotenv.StatusLoaded},
		{Name: "MID", Value: "1", Status: dotenv.StatusLoaded},
		{Name: "API", Value: "1", Status: dotenv.StatusOverrides},
		{Name: "PATH", Value: "1", Status: dotenv.StatusBlocked},
	}}
	m := gotoEnvPage(envViewerWith(t, r, nil, 120, 40))
	want := []string{"API", "MID", "PATH", "ZED", "alpha"}
	if got := envNames(m, ".env"); !reflect.DeepEqual(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
	// Sorting the rows must not disturb the startup report.
	if m.envReport.Entries[0].Name != "ZED" {
		t.Error("the report was reordered in place")
	}
	if got := m.settings.envCursor; got != 0 {
		t.Errorf("cursor = %d", got)
	}
	if r, _ := m.envSelected(); r.name != "API" {
		t.Errorf("first selection = %q, want the first name in sorted order", r.name)
	}
}

// The selected variable's name in the sidebar footer lines up with its value
// below it: both start two columns in.
func TestEnvFooterNameIsIndentedOneMoreSpace(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := gotoEnvPage(envViewerWith(t, sampleReport(), nil, 120, 40))
	m = pressKey(m, runeKey('s'))
	col := func(line, needle string) int {
		i := strings.Index(line, needle)
		if i < 0 {
			return -1
		}
		return utf8.RuneCountInString(line[:i])
	}
	lines := strings.Split(screen(m), "\n")
	for i, line := range lines {
		if !strings.Contains(line, "API_KEY  ·  loaded") {
			continue
		}
		nameCol, valueCol := col(line, "API_KEY"), col(lines[i+1], "abc123-secret")
		if nameCol < 0 || nameCol != valueCol {
			t.Fatalf("name at column %d, value at %d:\n%s\n%s", nameCol, valueCol, line, lines[i+1])
		}
		return
	}
	t.Fatal("no footer head found")
}

func TestEnvFooterLongNameStaysInsidePane(t *testing.T) {
	defer SetTheme(theme.Dark)
	long := strings.Repeat("N", 60)
	r := EnvReport{Source: ".env", Entries: []dotenv.Report{{Name: long, Value: "v", Status: dotenv.StatusLoaded}}}
	m := gotoEnvPage(envViewerWith(t, r, nil, 120, 40))
	for _, line := range strings.Split(screen(m), "\n") {
		if w := ansi.StringWidth(line); w > 120 {
			t.Fatalf("line is %d columns wide: %q", w, line)
		}
	}
}
