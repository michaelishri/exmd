package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reloadDoc = `# A

` + "```bash exec\nexport X=hi\n```\n\n# B\n\n```bash exec\necho \"X=${X:?missing}\"\n```\n"

// reloadViewer opens reloadDoc against a state file that lists X (empty).
func reloadViewer(t *testing.T) (Model, string) {
	t.Helper()
	m, _ := reloadStateViewer(t)
	return m, m.doc.Path
}

func reloadStateViewer(t *testing.T) (Model, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "r.md")
	if err := os.WriteFile(p, []byte(reloadDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	return withState(t, newViewerFromDoc(t, 120, 40, p, nil), "X=\n")
}

func editDoc(t *testing.T, p, src string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestReloadKeepsExportedVariables: whatever is edited, variables exported by
// earlier runs are still there when a later block is run after a reload.
func TestReloadKeepsExportedVariables(t *testing.T) {
	cases := map[string]struct {
		edit     func(string) string
		runIndex int
	}{
		"no edit":      {func(s string) string { return s }, 1},
		"prose":        {func(s string) string { return strings.Replace(s, "# B", "# B\n\nprose", 1) }, 1},
		"edit later":   {func(s string) string { return strings.Replace(s, "echo \"X=", "echo \"v X=", 1) }, 1},
		"edit earlier": {func(s string) string { return strings.Replace(s, "export X=hi", "export X=hi # c", 1) }, 1},
		"add after":    {func(s string) string { return s + "\n```bash exec\necho more\n```\n" }, 1},
		"add before": {func(s string) string {
			return strings.Replace(s, "# A", "# Z\n\n```bash exec\necho pre\n```\n\n# A", 1)
		}, 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			m, p := reloadViewer(t)
			m = runBlockAt(t, m, 1) // fails: X is still empty
			m = runBlockAt(t, m, 0)
			m = runBlockAt(t, m, 1)
			if m.inline[1].status != 0 {
				t.Fatalf("setup: B failed: %v", m.inline[1].lines)
			}
			editDoc(t, p, tc.edit(reloadDoc))
			m.reloadDocument()
			m = runBlockAt(t, m, tc.runIndex)
			if st := m.inline[tc.runIndex]; st.status != 0 || st.err != nil {
				t.Fatalf("rerun after reload failed: %v", st.lines)
			}
		})
	}
}

// TestReloadTwiceKeepsVariables: the state survives repeated reloads.
func TestReloadTwiceKeepsVariables(t *testing.T) {
	m, p := reloadViewer(t)
	m = runBlockAt(t, m, 0)
	for i := 0; i < 2; i++ {
		editDoc(t, p, strings.Replace(reloadDoc, "export X=hi", "export X=hi # "+string(rune('a'+i)), 1))
		m.reloadDocument()
	}
	m = runBlockAt(t, m, 1)
	if m.inline[1].status != 0 {
		t.Fatalf("B failed: %v", m.inline[1].lines)
	}
}

// TestReloadKeepsTrackedOrigins: a reload replays the session, and the
// Environment page must still say which block set a value.
func TestReloadKeepsTrackedOrigins(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m, p := reloadViewer(t)
	m = runBlockAt(t, m, 0)
	if got := m.track.src["X"].String(); got != "block 1" || m.track.values["X"] != "hi" {
		t.Fatalf("before reload X = %q from %q", m.track.values["X"], got)
	}
	editDoc(t, p, reloadDoc+"\nmore prose\n")
	m.reloadDocument()
	if got := m.track.src["X"].String(); got != "block 1" || m.track.values["X"] != "hi" {
		t.Errorf("after reload X = %q from %q", m.track.values["X"], got)
	}
}

// Without a state file the variables live in memory only (the --set ones);
// a reload keeps what blocks changed.
func TestReloadWithoutAStateFileKeepsSetVariables(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.md")
	if err := os.WriteFile(p, []byte(reloadDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, p, map[string]string{"X": ""})
	m = runBlockAt(t, m, 0)
	editDoc(t, p, reloadDoc+"\nmore prose\n")
	m.reloadDocument()
	m = runBlockAt(t, m, 1)
	if m.inline[1].status != 0 {
		t.Fatalf("B failed after a reload with no state file: %v", m.inline[1].lines)
	}
}

// TestReloadKeepsCursorOnEditedBlock: editing the selected block must not
// make the cursor vanish or the text jump.
func TestReloadKeepsCursorOnEditedBlock(t *testing.T) {
	m, p := reloadViewer(t)
	m.blockSel = 1
	m.revealBlock()
	offset := m.content.YOffset()
	editDoc(t, p, strings.Replace(reloadDoc, "echo \"X=", "echo \"v X=", 1))
	m.reloadDocument()
	if m.blockSel != 1 {
		t.Fatalf("blockSel = %d, want 1", m.blockSel)
	}
	if got := m.content.YOffset(); got != offset {
		t.Fatalf("scroll moved from %d to %d", offset, got)
	}
}

// TestReloadCursorClampsWhenBlocksRemoved: a cursor past the end lands on
// the last block.
func TestReloadCursorClampsWhenBlocksRemoved(t *testing.T) {
	m, p := reloadViewer(t)
	m.blockSel = 1
	editDoc(t, p, strings.Replace(reloadDoc, "export X=hi", "export X=changed", 1)[:strings.Index(reloadDoc, "# B")])
	m.reloadDocument()
	if m.blockSel != 0 {
		t.Fatalf("blockSel = %d, want 0", m.blockSel)
	}
}
