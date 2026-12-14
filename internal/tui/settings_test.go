package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/theme"
)

func pressKey(m Model, msg tea.KeyMsg) Model {
	next, _ := m.Update(msg)
	return next.(Model)
}

func runeKey(r rune) tea.KeyMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func TestSettingsOpenAndPages(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := newViewer(t, 120, 40)

	m = pressKey(m, runeKey(','))
	if !m.settings.open {
		t.Fatal("comma did not open settings")
	}
	if m.settings.page != settingsMenu {
		t.Fatalf("page = %v, want menu", m.settings.page)
	}
	view := m.View().Content
	if !strings.Contains(view, "Settings") {
		t.Fatal("settings panel missing from view")
	}
	if strings.Contains(view, m.doc.Path) {
		t.Fatal("file path should be hidden while settings own the pane")
	}
	if hints := m.keyHints(); !strings.Contains(hints, "enter open") {
		t.Fatalf("menu hints = %q", hints)
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.settings.page != settingsThemePage {
		t.Fatalf("page = %v, want theme list", m.settings.page)
	}
	if !strings.Contains(m.View().Content, "Settings / Theme") {
		t.Fatal("theme list missing from view")
	}
	if hints := m.keyHints(); !strings.Contains(hints, "preview") {
		t.Fatalf("theme hints = %q", hints)
	}
}

// TestSettingsFooterBand checks that the theme page gets a distinct sidebar
// footer band, and that pages without hints leave the whole pane to settings.
func TestSettingsFooterBand(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	defer SetTheme(theme.Dark)

	m := newViewer(t, 120, 40)
	leftWidth := railWidth + m.content.Width() + gutterWidth
	sidebar := func(m Model, fromEnd int) string {
		lines := strings.Split(m.View().Content, "\n")
		return string([]rune(lines[len(lines)-fromEnd])[leftWidth:])
	}

	m = pressKey(m, runeKey(','))
	band := sidebar(m, 2)
	if !strings.Contains(ansi.Strip(band), "enter open") {
		t.Fatalf("menu page footer hints missing: %q", band)
	}
	want := trueColorSeq(theme.Lift(theme.Dark.BackgroundPanel, 0.10), true)
	if !strings.Contains(sidebar(m, 3), want) || !strings.Contains(band, want) {
		t.Fatalf("menu footer band has no distinct shade (%s): %q", want, band)
	}

	// The left footer must not repeat the sidebar hints.
	lines := strings.Split(m.View().Content, "\n")
	left := string([]rune(ansi.Strip(lines[len(lines)-2]))[:leftWidth])
	if strings.Contains(left, "enter open") {
		t.Fatalf("settings hints duplicated in the left footer: %q", left)
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	band = sidebar(m, 2)
	if !strings.Contains(ansi.Strip(band), "preview") {
		t.Fatalf("theme page footer hints missing: %q", band)
	}
	if n := strings.Count(ansi.Strip(m.View().Content), "preview"); n != 1 {
		t.Fatalf("theme hints appear %d times, want 1", n)
	}
	if !strings.Contains(sidebar(m, 3), want) || !strings.Contains(band, want) {
		t.Fatalf("theme footer band has no distinct shade (%s): %q", want, band)
	}
}

func TestSettingsLivePreviewAndRevert(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	defer SetTheme(theme.Dark)
	m := newViewer(t, 120, 40)
	original := m.theme.Name

	m = pressKey(m, runeKey(','))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})

	if m.theme.Name == original {
		t.Fatal("arrow key did not preview a different theme")
	}
	if got := m.settings.themes[m.settings.cursor].Name; got != m.theme.Name {
		t.Fatalf("cursor theme = %q, active theme = %q", got, m.theme.Name)
	}
	if s := m.styles.info.Render("x"); s == "x" {
		t.Fatal("preview did not rebuild the viewer styles")
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.settings.open {
		t.Fatal("esc did not close settings")
	}
	if m.theme.Name != original {
		t.Fatalf("theme after esc = %q, want %q", m.theme.Name, original)
	}
}

func TestSettingsCommitSaves(t *testing.T) {
	defer SetTheme(theme.Dark)
	old := saveConfig
	defer func() { saveConfig = old }()

	var saved config.Config
	called := false
	saveConfig = func(c config.Config) error {
		called, saved = true, c
		return nil
	}

	m := newViewer(t, 120, 40)
	m = pressKey(m, runeKey(','))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	want := m.theme.Name
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if !called {
		t.Fatal("theme was not saved")
	}
	if saved.Theme != want {
		t.Fatalf("saved theme = %q, want %q", saved.Theme, want)
	}
	if m.settings.open {
		t.Fatal("enter did not close settings")
	}
	if m.theme.Name != want {
		t.Fatalf("theme after enter = %q, want %q", m.theme.Name, want)
	}
}

func TestSettingsSaveFailureKeepsSessionTheme(t *testing.T) {
	defer SetTheme(theme.Dark)
	old := saveConfig
	defer func() { saveConfig = old }()
	saveConfig = func(config.Config) error { return errors.New("disk full") }

	m := newViewer(t, 120, 40)
	m = pressKey(m, runeKey(','))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	want := m.theme.Name
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.theme.Name != want {
		t.Fatalf("theme after failed save = %q, want %q", m.theme.Name, want)
	}
	if !strings.Contains(m.flash, "session") {
		t.Fatalf("flash = %q, want a save warning", m.flash)
	}
}

func TestSettingsForcesSidebarOnNarrowTerminal(t *testing.T) {
	defer SetTheme(theme.Dark)
	m := newViewer(t, 60, 20)
	if m.outline.visible {
		t.Fatal("sidebar should be hidden at 60 columns")
	}
	m = pressKey(m, runeKey(','))
	if !m.outline.visible {
		t.Fatal("settings did not open the sidebar slot")
	}
	if !strings.Contains(m.View().Content, "Settings") {
		t.Fatal("settings panel missing on narrow terminal")
	}
}

// TestSettingsCommitKeepsOtherPreferences: saving a theme must not erase the
// other keys in the config file.
func TestSettingsCommitKeepsOtherPreferences(t *testing.T) {
	defer SetTheme(theme.Dark)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	off := false
	if err := config.Save(config.Config{Theme: "dark", SaveSessions: &off}); err != nil {
		t.Fatal(err)
	}
	m := newViewer(t, 120, 40)
	m = pressKey(m, runeKey(','))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	want := m.theme.Name
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	c, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Theme != want || c.SessionsEnabled() {
		t.Fatalf("config after commit = %+v, want theme %q with sessions off", c, want)
	}
}

// settingsConfig points the config at a fresh directory and returns a function
// that reads the saved preferences back.
func settingsConfig(t *testing.T, initial *config.Config) func() config.Config {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if initial != nil {
		if err := config.Save(*initial); err != nil {
			t.Fatal(err)
		}
	}
	return func() config.Config {
		t.Helper()
		c, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
}

func openSettings(t *testing.T) Model {
	t.Helper()
	return pressKey(newViewer(t, 120, 40), runeKey(','))
}

func TestSettingsMenuOrder(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := openSettings(t)

	view := ansi.Strip(m.View().Content)
	envAt := strings.Index(view, "Environment")
	fileAt := strings.Index(view, "Load .env file: on")
	wrapAt := strings.Index(view, "Wrap output: off")
	multiAt := strings.Index(view, "Multiple runs: off")
	themeAt := strings.Index(view, "Theme")
	if envAt < 0 || fileAt < 0 || wrapAt < 0 || multiAt < 0 || themeAt < 0 {
		t.Fatalf("menu is missing a row:\n%s", view)
	}
	if !(envAt < fileAt && fileAt < wrapAt && wrapAt < multiAt && multiAt < themeAt) {
		t.Fatalf("want Environment, Load .env file, Wrap output, Multiple runs, Theme in that order:\n%s", view)
	}
	if m.settings.menuRow != menuRowEnv {
		t.Fatalf("menu starts on row %d, want Environment", m.settings.menuRow)
	}
	if strings.Count(view, "Load .env file") != 1 {
		t.Fatal("the toggle must appear once")
	}
}

func TestSettingsMenuNavigation(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := openSettings(t)

	for _, tc := range []struct {
		name string
		key  tea.KeyMsg
		want int
	}{
		{"up at top stays", tea.KeyPressMsg{Code: tea.KeyUp}, menuRowEnv},
		{"k at top stays", runeKey('k'), menuRowEnv},
		{"down moves", tea.KeyPressMsg{Code: tea.KeyDown}, menuRowEnvFile},
		{"down again", tea.KeyPressMsg{Code: tea.KeyDown}, menuRowWrap},
		{"down to multiple runs", tea.KeyPressMsg{Code: tea.KeyDown}, menuRowParallel},
		{"down to the last row", tea.KeyPressMsg{Code: tea.KeyDown}, menuRowTheme},
		{"down at bottom stays", tea.KeyPressMsg{Code: tea.KeyDown}, menuRowTheme},
		{"j at bottom stays", runeKey('j'), menuRowTheme},
		{"up moves back", tea.KeyPressMsg{Code: tea.KeyUp}, menuRowParallel},
		{"k moves up", runeKey('k'), menuRowWrap},
		{"k again", runeKey('k'), menuRowEnvFile},
		{"k to the top", runeKey('k'), menuRowEnv},
		{"j moves down", runeKey('j'), menuRowEnvFile},
		{"tab moves down", tea.KeyPressMsg{Code: tea.KeyTab}, menuRowWrap},
		{"tab again", tea.KeyPressMsg{Code: tea.KeyTab}, menuRowParallel},
		{"tab to the last row", tea.KeyPressMsg{Code: tea.KeyTab}, menuRowTheme},
		{"tab wraps", tea.KeyPressMsg{Code: tea.KeyTab}, menuRowEnv},
		{"shift+tab wraps", tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, menuRowTheme},
		{"shift+tab moves up", tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, menuRowParallel},
		{"shift+tab again", tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, menuRowWrap},
	} {
		m = pressKey(m, tc.key)
		if m.settings.menuRow != tc.want {
			t.Fatalf("%s: row = %d, want %d", tc.name, m.settings.menuRow, tc.want)
		}
		if m.settings.page != settingsMenu {
			t.Fatalf("%s: left the menu page", tc.name)
		}
	}
}

func TestSettingsMenuRowIsHighlighted(t *testing.T) {
	defer useProfile(colorprofile.TrueColor)()
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := openSettings(t)
	primary := trueColorSeq(theme.Dark.Primary, true)

	rowWith := func(m Model, text string) string {
		for _, line := range strings.Split(m.View().Content, "\n") {
			if strings.Contains(ansi.Strip(line), text) {
				return line
			}
		}
		t.Fatalf("no row contains %q", text)
		return ""
	}
	if !strings.Contains(rowWith(m, "Environment"), primary) || strings.Contains(rowWith(m, "Load .env file"), primary) {
		t.Fatal("Environment should be the highlighted row at first")
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if strings.Contains(rowWith(m, "Environment"), primary) || !strings.Contains(rowWith(m, "Load .env file"), primary) {
		t.Fatal("the highlight did not move to the .env row")
	}
}

func TestSettingsEnterOnThemeStillOpensThemePage(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := openSettings(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.settings.page != settingsThemePage {
		t.Fatalf("page = %v, want the theme list", m.settings.page)
	}
}

func TestSettingsToggleSavesAndStaysOnMenu(t *testing.T) {
	defer SetTheme(theme.Dark)
	read := settingsConfig(t, nil)
	m := openSettings(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.settings.page != settingsMenu || !m.settings.open {
		t.Fatal("toggling must keep the menu open")
	}
	if read().EnvFileEnabled() {
		t.Fatal("load_env_file was not saved as off")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Load .env file: off") {
		t.Fatal("the row does not show off")
	}
	if !strings.Contains(m.flash, "off") || !strings.Contains(m.flash, "next time") {
		t.Fatalf("flash = %q, want the new state and when it applies", m.flash)
	}

	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !read().EnvFileEnabled() || !strings.Contains(ansi.Strip(m.View().Content), "Load .env file: on") {
		t.Fatal("a second toggle did not turn it back on")
	}
	if c := read(); c.LoadEnvFile == nil || !*c.LoadEnvFile {
		t.Fatalf("the saved value should be an explicit true: %+v", c)
	}
}

func TestSettingsToggleReflectsSavedPreferenceOnOpen(t *testing.T) {
	defer SetTheme(theme.Dark)
	off := false
	settingsConfig(t, &config.Config{LoadEnvFile: &off})
	m := openSettings(t)
	if !strings.Contains(ansi.Strip(m.View().Content), "Load .env file: off") {
		t.Fatal("the panel ignores the saved preference")
	}
}

func TestSettingsToggleKeepsOtherPreferences(t *testing.T) {
	defer SetTheme(theme.Dark)
	off := false
	read := settingsConfig(t, &config.Config{Theme: "nord", SaveSessions: &off})
	m := openSettings(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	c := read()
	if c.Theme != "nord" || c.SessionsEnabled() || c.EnvFileEnabled() {
		t.Fatalf("config after toggle = %+v; want nord, sessions off, .env off", c)
	}
}

// TestThemeCommitKeepsEnvFilePreference is the other direction: saving a
// theme must not erase the new key.
func TestThemeCommitKeepsEnvFilePreference(t *testing.T) {
	defer SetTheme(theme.Dark)
	off := false
	read := settingsConfig(t, &config.Config{LoadEnvFile: &off})
	m := openSettings(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if read().EnvFileEnabled() {
		t.Fatal("saving a theme turned .env loading back on")
	}
}

func TestSettingsToggleSaveFailure(t *testing.T) {
	defer SetTheme(theme.Dark)
	old := saveConfig
	defer func() { saveConfig = old }()
	saveConfig = func(config.Config) error { return errors.New("disk full") }
	settingsConfig(t, nil)

	m := openSettings(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !strings.Contains(m.flash, "not saved") || !strings.Contains(m.flash, "disk full") {
		t.Fatalf("flash = %q, want a save warning", m.flash)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Load .env file: off") {
		t.Fatal("the row should still show the choice made in this panel")
	}
}

func TestSettingsEscKeepsToggledPreference(t *testing.T) {
	defer SetTheme(theme.Dark)
	read := settingsConfig(t, nil)
	m := openSettings(t)
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.settings.open {
		t.Fatal("esc did not close settings")
	}
	if read().EnvFileEnabled() {
		t.Fatal("esc reverted a saved preference")
	}
}

// TestSettingsToggleDoesNotChangeRunningEnvironment: the host environment is
// fixed at startup, so flipping the preference must not touch it.
func TestSettingsToggleDoesNotChangeRunningEnvironment(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := newViewer(t, 120, 40).WithHostEnv([]string{"A=1"})
	m = pressKey(m, runeKey(','))
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.hostEnv) != 1 || m.hostEnv[0] != "A=1" {
		t.Fatalf("hostEnv = %v, want it untouched", m.hostEnv)
	}
}

func TestSettingsMenuFooterHints(t *testing.T) {
	defer SetTheme(theme.Dark)
	settingsConfig(t, nil)
	m := openSettings(t)

	if got := m.settingsFooterText(); got != "↑↓ move · enter open · esc close" {
		t.Fatalf("Theme row hints = %q", got)
	}
	m = pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := m.settingsFooterText(); got != "↑↓ move · enter toggle · esc close" {
		t.Fatalf(".env row hints = %q", got)
	}
	if m.keyHints() != m.settingsFooterText() {
		t.Fatal("the footer and key hints disagree")
	}
	view := ansi.Strip(m.View().Content)
	if n := strings.Count(view, "enter toggle"); n != 1 {
		t.Fatalf("toggle hints appear %d times, want 1", n)
	}
	for _, line := range strings.Split(m.settingsFooterText(), "\n") {
		if ansi.StringWidth(line)+2 > sidebarCols {
			t.Fatalf("hint %q does not fit the sidebar", line)
		}
	}
}
