package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/michaelishri/exmd/internal/config"
	"github.com/michaelishri/exmd/internal/theme"
)

type settingsPage int

const (
	settingsMenu settingsPage = iota
	settingsThemePage
	settingsEnvPage
)

// The rows of the settings menu, in display order.
const (
	menuRowEnv = iota
	menuRowEnvFile
	menuRowWrap
	menuRowParallel
	menuRowTheme
	menuRows
)

// settingsModel holds the settings panel state. "original" is the theme in
// effect when the panel was opened, so Esc can restore it without a save.
type settingsModel struct {
	open     bool
	page     settingsPage
	cursor   int // highlighted theme on the theme page
	offset   int
	original theme.Theme
	themes   []theme.Theme

	// menuRow is the highlighted row of the menu page; envFile is the
	// load_env_file preference as shown there.
	menuRow int
	envFile bool

	// The Environment page: the highlighted variable, the first visible row,
	// and whether .env values are shown. Values start hidden every time the
	// page opens.
	envCursor int
	envOffset int
	envShow   bool
}

// saveConfig is a variable so tests can intercept writes.
var saveConfig = config.Save

func newSettingsModel(current theme.Theme) settingsModel {
	s := settingsModel{original: current, envFile: true}
	if cfg, err := config.Load(); err == nil {
		s.envFile = cfg.EnvFileEnabled()
	}
	for _, name := range theme.Names() {
		if name == "auto" {
			continue
		}
		th, err := theme.Resolve(name, true)
		if err != nil {
			continue
		}
		if th.Name == current.Name {
			s.cursor = len(s.themes)
		}
		s.themes = append(s.themes, th)
	}
	return s
}

// openSettings captures the current theme and forces the sidebar slot open
// so the panel has somewhere to render.
func (m *Model) openSettings() {
	m.settings = newSettingsModel(m.theme)
	m.flash = ""
	m.settings.open = true
	m.relayout()
}

// closeSettings restores the theme from before the panel was opened.
func (m *Model) closeSettings() {
	if !m.settings.open {
		return
	}
	m.settings.open = false
	m.applyTheme(m.settings.original)
}

// applyTheme re-points every layer at th: this model's theme and styles,
// and the rendered document, outline and inline boxes. Closing the panel
// without ever moving the theme cursor re-applies the theme it started
// with; that needs no relayout unless the sidebar's visibility flips
// with the panel (it forces the sidebar slot open while it is up).
func (m *Model) applyTheme(th theme.Theme) {
	same := m.laidOut && th.Name == m.theme.Name
	m.theme = th
	m.styles = newStyles(th)
	if same && (m.settings.open || m.width >= minSidebarWidth) == m.outline.visible {
		return
	}
	m.relayout()
}

// settingsFooterText is the hint shown in the sidebar footer while settings
// are open, so it is never repeated in the left footer band.
func (m Model) settingsFooterText() string {
	if !m.settings.open {
		return ""
	}
	if m.settings.page == settingsThemePage {
		return "↑↓ preview · enter save · esc cancel"
	}
	if m.settings.page == settingsEnvPage {
		toggle := "s show"
		if m.settings.envShow {
			toggle = "s hide"
		}
		return "↑↓ move · c copy · " + toggle + " · tab back · esc close"
	}
	if m.settings.menuRow == menuRowEnvFile || m.settings.menuRow == menuRowWrap || m.settings.menuRow == menuRowParallel {
		return "↑↓ move · enter toggle · esc close"
	}
	return "↑↓ move · enter open · esc close"
}

// openEnvPage shows the Environment page with every .env value hidden.
func (m *Model) openEnvPage() {
	m.settings.page = settingsEnvPage
	m.settings.envShow = false
	m.settings.envCursor, m.settings.envOffset = 0, 0
}

// handleEnvKey routes keys on the Environment page.
func (m *Model) handleEnvKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		m.closeSettings()
	case "j", "down":
		m.envScroll(1)
	case "k", "up":
		m.envScroll(-1)
	case "s":
		m.settings.envShow = !m.settings.envShow
	case "c":
		return m.copyEnvRow(), true
	case "tab", "shift+tab":
		m.settings.page = settingsMenu
		m.settings.envShow = false
	}
	return nil, true
}

// copyEnvRow copies the selected variable's real value, even while values are
// hidden on screen. The footer names the variable and never shows the value.
func (m *Model) copyEnvRow() tea.Cmd {
	r, ok := m.envSelected()
	switch {
	case !ok:
		m.flash = "nothing to copy"
	case r.value == "":
		m.flash = envCell(r.name) + " is empty — nothing copied"
	default:
		m.flash = envCopyFlash(r.name)
		return copyToClipboard(r.value)
	}
	return nil
}

// toggleEnvFile flips the load_env_file preference and saves it. The host
// environment is fixed when the viewer starts, so the change
// applies to the next launch, not to blocks already running here.
func (m *Model) toggleEnvFile() {
	next := !m.settings.envFile
	m.settings.envFile = next
	// Keep every other saved preference: only this one changes.
	cfg, _ := config.Load()
	cfg.LoadEnvFile = &next
	if err := saveConfig(cfg); err != nil {
		m.flash = ".env loading not saved: " + err.Error()
		return
	}
	m.flash = ".env loading " + onOff(next) + " — applies next time exmd starts"
}

// toggleParallelRuns flips the allow_parallel_runs preference and saves it.
// The change applies at once: blocks already running keep going either way,
// and turning it off only stops new blocks from starting while others run.
func (m *Model) toggleParallelRuns() {
	next := !m.allowParallelRuns
	m.allowParallelRuns = next
	// Keep every other saved preference: only this one changes.
	cfg, _ := config.Load()
	cfg.AllowParallelRuns = &next
	if err := saveConfig(cfg); err != nil {
		m.flash = "multiple runs not saved: " + err.Error()
		return
	}
	m.flash = "multiple runs " + onOff(next)
}

// previewTheme moves the cursor and immediately repaints the whole app with
// the highlighted theme.
func (m *Model) previewTheme(index int) {
	if len(m.settings.themes) == 0 {
		return
	}
	m.settings.cursor = clamp(index, 0, len(m.settings.themes)-1)
	m.applyTheme(m.settings.themes[m.settings.cursor])

	rows := max(1, m.paneHeight-4)
	if m.settings.cursor < m.settings.offset {
		m.settings.offset = m.settings.cursor
	}
	if m.settings.cursor >= m.settings.offset+rows {
		m.settings.offset = m.settings.cursor - rows + 1
	}
}

// commitTheme keeps the previewed theme and saves it. A write failure still
// leaves the new theme active for this session.
func (m *Model) commitTheme() {
	if len(m.settings.themes) == 0 {
		return
	}
	th := m.settings.themes[m.settings.cursor]
	m.settings.open = false
	m.applyTheme(th)
	// Keep every other saved preference: only the theme changes here.
	cfg, _ := config.Load()
	cfg.Theme = th.Name
	if err := saveConfig(cfg); err != nil {
		m.flash = "theme kept for this session: " + err.Error()
	} else {
		m.flash = "theme set to " + th.Name
	}
}

// handleSettingsKey routes keys while the panel is open. ctrl+c passes
// through so the user can always quit.
func (m *Model) handleSettingsKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if msg.String() == "ctrl+c" {
		return nil, false
	}
	if m.settings.page == settingsMenu {
		switch msg.String() {
		case "esc", "v", ",":
			m.closeSettings()
		case "j", "down":
			m.settings.menuRow = clamp(m.settings.menuRow+1, 0, menuRows-1)
		case "k", "up":
			m.settings.menuRow = clamp(m.settings.menuRow-1, 0, menuRows-1)
		case "tab":
			m.settings.menuRow = (m.settings.menuRow + 1) % menuRows
		case "shift+tab":
			m.settings.menuRow = (m.settings.menuRow + menuRows - 1) % menuRows
		case "enter":
			switch m.settings.menuRow {
			case menuRowTheme:
				m.settings.page = settingsThemePage
			case menuRowEnvFile:
				m.toggleEnvFile()
			case menuRowWrap:
				m.toggleWrapOutput()
			case menuRowParallel:
				m.toggleParallelRuns()
			case menuRowEnv:
				m.openEnvPage()
			}
		}
		return nil, true
	}

	if m.settings.page == settingsEnvPage {
		return m.handleEnvKey(msg)
	}

	switch msg.String() {
	case "esc":
		m.closeSettings()
	case "j", "down":
		m.previewTheme(m.settings.cursor + 1)
	case "k", "up":
		m.previewTheme(m.settings.cursor - 1)
	case "enter":
		m.commitTheme()
	case "tab", "shift+tab":
		m.settings.page = settingsMenu
	}
	return nil, true
}
