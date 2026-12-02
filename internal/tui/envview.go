package tui

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelishri/exmd/internal/dotenv"
	"github.com/michaelishri/exmd/internal/termsafe"
)

const (
	// hiddenValue stands in for every hidden .env value. It has a fixed
	// length so a value's length is not given away.
	hiddenValue = "••••••••"
	// envDetailRows is the height of the selected-variable area at the foot
	// of the page. Short panes drop it.
	envDetailRows    = 5
	envDetailMinPane = 16
)

type envRowKind int

const (
	envRowHeader envRowKind = iota
	envRowNote
	envRowBlank
	envRowVar
)

// envRow is one line of the Environment page.
type envRow struct {
	kind   envRowKind
	text   string // header or note text
	name   string
	value  string
	secret bool   // a .env value: hidden until the reader asks
	absent bool   // a declared global with no value
	label  string // status (.env) or origin (globals), right-aligned
}

// envRows builds the page from the startup report and the live globals. It
// is cheap and runs on every render, so the page follows each finished block.
func (m Model) envRows() []envRow {
	var rows []envRow
	r := m.envReport

	header := ".env"
	if r.Source != "" {
		header = r.Source
	}
	rows = append(rows, envRow{kind: envRowHeader, text: header})
	if r.Note != "" {
		rows = append(rows, envRow{kind: envRowNote, text: r.Note})
	}
	switch {
	case m.settings.envFile && r.PrefOff:
		rows = append(rows, envRow{kind: envRowNote, text: "now on — applies next launch"})
	case !m.settings.envFile && !r.PrefOff && !r.Explicit && len(r.Entries) > 0:
		rows = append(rows, envRow{kind: envRowNote, text: "now off — applies next launch"})
	}
	entries := append([]dotenv.Report(nil), r.Entries...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	for _, e := range entries {
		rows = append(rows, envRow{
			kind: envRowVar, name: e.Name, value: e.Value, secret: true,
			label: m.envStatus(e),
		})
	}

	rows = append(rows, envRow{kind: envRowBlank}, envRow{kind: envRowHeader, text: "Globals"})
	names := make([]string, 0, len(m.doc.Globals))
	for name := range m.doc.Globals {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		rows = append(rows, envRow{kind: envRowNote, text: "the document declares no globals"})
	}
	for _, name := range names {
		v, present := m.track.values[name]
		src := m.track.src[name]
		// A value that came from the environment can be a secret, so it is
		// hidden like a .env value until the reader asks.
		row := envRow{kind: envRowVar, name: name, value: v, absent: !present,
			secret: present && src.kind == originEnv}
		switch {
		case present:
			row.label = src.String()
		case src.kind == originUnset:
			row.label = src.String()
		default:
			row.label = "absent"
		}
		rows = append(rows, row)
	}
	return rows
}

// envStatus says what blocks see for one .env entry. The file beats the shell;
// a later --env-file or --set beats the file (SPEC.md §2.2).
func (m Model) envStatus(e dotenv.Report) string {
	if e.Status == dotenv.StatusBlocked {
		return "ignored"
	}
	if _, declared := m.doc.Globals[e.Name]; declared {
		if _, set := m.overrides[e.Name]; set {
			return "--set wins"
		}
		if seed, ok := m.doc.EnvSeeds[e.Name]; ok && seed.Source != m.envReport.Source {
			return "overridden by " + seed.Source
		}
		return "sets global"
	}
	if e.Status == dotenv.StatusOverrides {
		return "overrides shell"
	}
	return "loaded"
}

// envSelectable returns the display index of every variable row.
func envSelectable(rows []envRow) []int {
	var idx []int
	for i, r := range rows {
		if r.kind == envRowVar {
			idx = append(idx, i)
		}
	}
	return idx
}

// envListHeight is how many rows of the list fit in a pane of the given
// height: below the title, above the detail area.
func envListHeight(paneHeight int) int {
	detail := 0
	if paneHeight >= envDetailMinPane {
		detail = envDetailRows
	}
	return max(1, paneHeight-4-detail)
}

// envOffset keeps the selected row inside the visible window.
func envOffset(offset, selected, visible, total int) int {
	offset = clamp(offset, 0, max(0, total-visible))
	if selected < offset {
		offset = selected
	}
	if selected >= offset+visible {
		offset = selected - visible + 1
	}
	return clamp(offset, 0, max(0, total-visible))
}

// envScroll moves the page's cursor by delta variables and scrolls to it.
func (m *Model) envScroll(delta int) {
	rows := m.envRows()
	sel := envSelectable(rows)
	if len(sel) == 0 {
		return
	}
	m.settings.envCursor = clamp(m.settings.envCursor+delta, 0, len(sel)-1)
	m.settings.envOffset = envOffset(m.settings.envOffset, sel[m.settings.envCursor],
		envListHeight(m.paneHeight), len(rows))
}

// envCell makes a value fit on one line: newlines and tabs become visible
// marks and control characters are neutralised.
func envCell(s string) string {
	s = strings.ReplaceAll(s, "\n", "⏎")
	s = strings.ReplaceAll(s, "\t", "⇥")
	return termsafe.Visible(s)
}

// envValueText is how a row's value reads on screen.
func (m Model) envValueText(r envRow) string {
	switch {
	case r.absent:
		return "–"
	case r.value == "":
		return "(empty)"
	case r.secret && !m.settings.envShow:
		return hiddenValue
	}
	return envCell(r.value)
}

// envSelected returns the row under the page's cursor.
func (m Model) envSelected() (envRow, bool) {
	rows := m.envRows()
	sel := envSelectable(rows)
	if len(sel) == 0 {
		return envRow{}, false
	}
	return rows[sel[clamp(m.settings.envCursor, 0, len(sel)-1)]], true
}

// renderEnvPage fills rows (title already placed) with the Environment page.
func (m Model) renderEnvPage(rows []string, width int, base, title, selected lipgloss.Style) {
	height := len(rows)
	list := m.envRows()
	sel := envSelectable(list)
	cursor := clamp(m.settings.envCursor, 0, max(0, len(sel)-1))
	selIdx := -1
	if len(sel) > 0 {
		selIdx = sel[cursor]
	}

	visible := envListHeight(height)
	offset := envOffset(m.settings.envOffset, max(selIdx, 0), visible, len(list))

	labelW, nameW := 0, 0
	for _, r := range list {
		if r.kind != envRowVar {
			continue
		}
		labelW = max(labelW, ansi.StringWidth(r.label))
		nameW = max(nameW, ansi.StringWidth(envCell(r.name)))
	}
	labelW = min(labelW, 16)
	nameW = min(nameW, 18)
	valueW := width - 2 - nameW - 2 - 1 - labelW
	if valueW < 6 {
		nameW = max(4, nameW-(6-valueW))
		valueW = max(1, width-2-nameW-2-1-labelW)
	}

	for i := 0; i < visible; i++ {
		index := offset + i
		if index >= len(list) || 3+i >= len(rows) {
			break
		}
		r := list[index]
		switch r.kind {
		case envRowHeader:
			rows[3+i] = title.Render(" " + ansi.Truncate(envCell(r.text), width-2, "…"))
		case envRowNote:
			rows[3+i] = base.Render("  " + ansi.Truncate(envCell(r.text), width-3, "…"))
		case envRowBlank:
			rows[3+i] = base.Render("")
		case envRowVar:
			line := "  " + padCell(envCell(r.name), nameW) + "  " +
				padCell(m.envValueText(r), valueW) + " " + padCell(r.label, labelW)
			if index == selIdx {
				rows[3+i] = selected.Render(line)
			} else {
				rows[3+i] = base.Render(line)
			}
		}
	}

	if height < envDetailMinPane || selIdx < 0 {
		return
	}
	r := list[selIdx]
	top := height - envDetailRows
	head := envCell(r.name)
	if r.label != "" {
		head += "  ·  " + envCell(r.label)
	}
	rows[top+1] = title.Render("  " + ansi.Truncate(head, width-3, "…"))
	for i, line := range m.envDetailLines(r, width-4) {
		if top+2+i < height {
			rows[top+2+i] = base.Render("  " + line)
		}
	}
}

// envDetailLines is the selected variable's whole value, wrapped, up to three
// lines. A hidden secret shows how to reveal it instead.
func (m Model) envDetailLines(r envRow, width int) []string {
	const maxLines = 3
	switch {
	case r.absent:
		return []string{"(not set)"}
	case r.value == "":
		return []string{"(empty)"}
	case r.secret && !m.settings.envShow:
		return []string{"(hidden — press s to show)"}
	}
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(r.value, "\t", "⇥"), "\n") {
		line = termsafe.Visible(line)
		out = append(out, strings.Split(ansi.Hardwrap(line, max(1, width), true), "\n")...)
	}
	if len(out) > maxLines {
		out = out[:maxLines]
		out[maxLines-1] = ansi.Truncate(out[maxLines-1], max(1, width-1), "") + "…"
	}
	return out
}

// padCell truncates or pads s to exactly w columns.
func padCell(s string, w int) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if n := ansi.StringWidth(s); n < w {
		s += strings.Repeat(" ", w-n)
	}
	return s
}

// envCopyFlash is the footer message after a copy.
func envCopyFlash(name string) string {
	return fmt.Sprintf("copied %s", envCell(name))
}
