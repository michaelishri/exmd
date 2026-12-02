package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/michaelishri/exmd/internal/session"
	"github.com/michaelishri/exmd/internal/statefile"
)

const stateDoc = "# State\n\n" +
	"```bash exec\nexport NAME=\"Ada Lovelace\"\nexport COUNT=3\necho \"one: $NAME\"\n```\n\n" +
	"```bash exec\nexport NAME=\"two words\"\necho \"two sees [$NAME] [$COUNT] [$KEEP]\"\n```\n\n" +
	"```bash exec\nunset COUNT\necho \"three [${COUNT-gone}]\"\n```\n\n" +
	"```bash exec\nexport NOT_LISTED=1\necho \"four [${NOT_LISTED-unset}]\"\n```\n\n" +
	"```bash exec\nexport NAME=$'line one\\nline \"two\"'\n```\n\n" +
	"```bash exec\nexport COUNT=9\nexit 4\n```\n"

// stateViewer opens stateDoc against a state file with the given content.
func stateViewer(t *testing.T, content string) (Model, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "state.md")
	if err := os.WriteFile(p, []byte(stateDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	return withState(t, newViewerFromDoc(t, 120, 40, p, nil), content)
}

func outputOf(m Model, index int) string { return strings.Join(m.inline[index].lines, "\n") }

func TestExportIsWrittenBackToTheStateFileInPlace(t *testing.T) {
	m, path := stateViewer(t, "# Who ran this\nNAME=anonymous   # the person\nCOUNT=0\n\n# Not used by blocks\nKEEP='kept as is'\n")
	runBlockAt(t, m, 0)
	want := "# Who ran this\nNAME=Ada Lovelace   # the person\nCOUNT=3\n\n# Not used by blocks\nKEEP='kept as is'\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("state file:\n%s\nwant:\n%s", got, want)
	}
}

func TestStateFileIsUpdatedAfterEachBlockNotAtTheEnd(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=\n")
	m = runBlockAt(t, m, 0)
	if got := readFile(t, path); got != "NAME=Ada Lovelace\nCOUNT=3\n" {
		t.Fatalf("after block 1: %q", got)
	}
	runBlockAt(t, m, 1)
	if got := readFile(t, path); got != "NAME=two words\nCOUNT=3\n" {
		t.Fatalf("after block 2: %q", got)
	}
}

func TestLaterBlocksSeeValuesFromEarlierOnes(t *testing.T) {
	m, _ := stateViewer(t, "NAME=\nCOUNT=\nKEEP=from the file\n")
	m = runBlockAt(t, m, 0)
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "two sees [two words] [3] [from the file]") {
		t.Fatalf("output = %q", got)
	}
}

func TestUnsetLeavesTheLineWithAnEmptyValue(t *testing.T) {
	m, path := stateViewer(t, "# top\nNAME=x\nCOUNT=5   # how many\n")
	m = runBlockAt(t, m, 2)
	if got, want := readFile(t, path), "# top\nNAME=x\nCOUNT=   # how many\n"; got != want {
		t.Fatalf("state file = %q, want %q (the line must stay, emptied)", got, want)
	}
	// Inside the block the unset is real; the next block sees the name set
	// but empty, as the file now says.
	if got := outputOf(m, 2); !strings.Contains(got, "three [gone]") {
		t.Fatalf("output = %q", got)
	}
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "[two words] []") {
		t.Fatalf("a later block should see COUNT empty: %q", got)
	}
	if got := m.track.src["COUNT"].String(); got != "unset by block 3" {
		t.Errorf("origin = %q", got)
	}
}

func TestExportOfAnUnlistedNameIsIgnored(t *testing.T) {
	m, path := stateViewer(t, "NAME=x\n")
	before := readFile(t, path)
	m = runBlockAt(t, m, 3)
	if readFile(t, path) != before {
		t.Fatalf("an unlisted export reached the file: %q", readFile(t, path))
	}
	if got := outputOf(m, 3); !strings.Contains(got, "four [1]") {
		t.Fatalf("a block always sees its own export: %q", got)
	}
	// A later block does not.
	m = runBlockAt(t, m, 1)
	if _, ok := m.vars["NOT_LISTED"]; ok {
		t.Fatal("an unlisted export became a variable")
	}
}

func TestSettingTheSameValueDoesNotRewriteTheFile(t *testing.T) {
	m, path := stateViewer(t, "NAME   =   'Ada Lovelace'   # already right\nCOUNT=3\n")
	before := readFile(t, path)
	info, _ := os.Stat(path)
	runBlockAt(t, m, 0)
	if readFile(t, path) != before {
		t.Fatalf("state file = %q", readFile(t, path))
	}
	after, _ := os.Stat(path)
	if !after.ModTime().Equal(info.ModTime()) {
		t.Error("the file was rewritten although nothing changed")
	}
}

func TestMultilineAndQuotedValuesRoundTripThroughTheFile(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=\n")
	m = runBlockAt(t, m, 4)
	want := "line one\nline \"two\""
	again, err := statefile.Read(path)
	if err != nil {
		t.Fatalf("the written file does not parse: %v\n%s", err, readFile(t, path))
	}
	if got, _ := again.Get("NAME"); got != want {
		t.Fatalf("NAME reads back as %q, want %q (file %q)", got, want, readFile(t, path))
	}
	if m.vars["NAME"] != want {
		t.Fatalf("the in-memory value differs from the file: %q", m.vars["NAME"])
	}
}

func TestFailingBlockStillWritesItsChanges(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=1\n")
	m = runBlockAt(t, m, 5)
	if m.inline[5].status != 4 {
		t.Fatalf("status = %d", m.inline[5].status)
	}
	if got := readFile(t, path); got != "NAME=\nCOUNT=9\n" {
		t.Fatalf("state file = %q", got)
	}
}

// What a person edits in the file while the viewer is open is kept: only the
// values a block changed are written.
func TestEditsMadeToTheFileDuringTheRunSurvive(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=1\nKEEP=old\n")
	if err := os.WriteFile(path, []byte("# edited while running\nNAME=\nCOUNT=1\nKEEP=new value   # by hand\nADDED=by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runBlockAt(t, m, 0)
	want := "# edited while running\nNAME=Ada Lovelace\nCOUNT=3\nKEEP=new value   # by hand\nADDED=by hand\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("state file:\n%s\nwant:\n%s", got, want)
	}
}

func TestFailedUpdateIsReportedAndTheRunGoesOn(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m = runBlockAt(t, m, 0)
	if !strings.Contains(m.flash, "cannot update state file") {
		t.Fatalf("flash = %q", m.flash)
	}
	if m.inline[0].status != 0 || m.inline[0].err != nil {
		t.Fatalf("the block should not fail because the file is gone: %+v", m.inline[0])
	}
	// The values are still held in memory for the next block.
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "two sees [two words] [3]") {
		t.Fatalf("output = %q", got)
	}
	// Putting the file back lets the next change through, with every value
	// that changed in the meantime.
	if err := os.WriteFile(path, []byte("NAME=\nCOUNT=\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = runBlockAt(t, m, 5)
	if got := readFile(t, path); got != "NAME=two words\nCOUNT=9\n" {
		t.Fatalf("after the file came back: %q", got)
	}
}

func TestABrokenFileMidRunIsReportedNotOverwritten(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=\n")
	broken := "NAME=\nthis is not a variable\n"
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	m = runBlockAt(t, m, 0)
	if !strings.Contains(m.flash, "cannot update state file") || !strings.Contains(m.flash, "run.env:2") {
		t.Fatalf("flash = %q, want the file and the line of the problem", m.flash)
	}
	if readFile(t, path) != broken {
		t.Fatalf("a file the person is mid-edit on was overwritten: %q", readFile(t, path))
	}
}

func TestEmptyValueSurvivesAsSetButEmpty(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=\nKEEP=\n")
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "two sees [two words] [] []") {
		t.Fatalf("output = %q", got)
	}
	if got := readFile(t, path); !strings.Contains(got, "KEEP=\n") {
		t.Fatalf("an untouched empty value changed: %q", got)
	}
}

// --- --set ---

func TestSetNamesBecomeVariablesBlocksMayExport(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "state.md")
	if err := os.WriteFile(p, []byte(stateDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, p, map[string]string{"COUNT": "7", "EXTRA": "x"})
	m, path := withState(t, m, "NAME=\n")
	// The launcher wrote the --set values into the file.
	if got := readFile(t, path); got != "NAME=\nCOUNT=7\nEXTRA=x\n" {
		t.Fatalf("state file = %q", got)
	}
	m = runBlockAt(t, m, 0)
	if got := readFile(t, path); got != "NAME=Ada Lovelace\nCOUNT=3\nEXTRA=x\n" {
		t.Fatalf("a block must be able to export a --set name: %q", got)
	}
	if m.track.src["EXTRA"].String() != "--set" || m.track.src["COUNT"].String() != "block 1" {
		t.Errorf("origins: EXTRA %v, COUNT %v", m.track.src["EXTRA"], m.track.src["COUNT"])
	}
}

func TestSetWithoutAStateFileLivesInMemoryOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	p := filepath.Join(dir, "state.md")
	if err := os.WriteFile(p, []byte(stateDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, p, map[string]string{"NAME": "from --set", "COUNT": "1"})
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "two sees [two words] [1]") {
		t.Fatalf("output = %q", got)
	}
	if m.vars["NAME"] != "two words" {
		t.Errorf("the export did not change the in-memory variable: %v", m.vars)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("files appeared next to the document: %v", entries)
	}
}

func TestWithoutAnyVariablesEveryExportIsIgnored(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "state.md")
	if err := os.WriteFile(p, []byte(stateDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, p, nil)
	m = runBlockAt(t, m, 0)
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "two sees [two words] [] []") {
		t.Fatalf("output = %q: block 1's exports must not reach block 2", got)
	}
	if len(m.vars) != 0 {
		t.Errorf("vars = %v", m.vars)
	}
}

// --- r reads the file again ---

func TestReloadReadsAnEditedStateFile(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=1\nKEEP=old\n")
	m = runBlockAt(t, m, 0)
	if err := os.WriteFile(path, []byte("NAME=Ada Lovelace\nCOUNT=3\nKEEP=edited by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey('r'))
	if !strings.Contains(m.flash, "state file re-read") {
		t.Fatalf("flash = %q", m.flash)
	}
	m = runBlockAt(t, m, 1)
	if got := outputOf(m, 1); !strings.Contains(got, "two sees [two words] [3] [edited by hand]") {
		t.Fatalf("output = %q", got)
	}
	if got := m.track.src["KEEP"].String(); got != "state file" {
		t.Errorf("KEEP origin = %q", got)
	}
	if got := m.track.src["NAME"].String(); got != "block 2" {
		t.Errorf("NAME origin = %q", got)
	}
}

func TestReloadWithABrokenStateFileChangesNothing(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=1\nKEEP=old\n")
	m = runBlockAt(t, m, 0)
	before := string(m.doc.Source)
	if err := os.WriteFile(path, []byte("NAME=\nNAME=twice\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey('r'))
	if !strings.Contains(m.flash, "reload failed") || !strings.Contains(m.flash, "already set") {
		t.Fatalf("flash = %q", m.flash)
	}
	if string(m.doc.Source) != before || m.inline[0] == nil || !m.inline[0].done {
		t.Fatal("a failed reload changed the viewer")
	}
	// Fixing the file makes the next reload work.
	if err := os.WriteFile(path, []byte("NAME=fixed\nCOUNT=1\nKEEP=old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey('r'))
	if !strings.Contains(m.flash, "reloaded") {
		t.Fatalf("flash = %q", m.flash)
	}
	if m.vars["NAME"] != "fixed" {
		t.Errorf("NAME = %q", m.vars["NAME"])
	}
}

func TestReloadWhenTheStateFileIsGoneIsReported(t *testing.T) {
	m, path := stateViewer(t, "NAME=\n")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m = pressKey(m, runeKey('r'))
	if !strings.Contains(m.flash, "reload failed") {
		t.Fatalf("flash = %q", m.flash)
	}
}

func TestReloadDoesNotWriteTheStateFile(t *testing.T) {
	m, path := stateViewer(t, "# keep\nNAME=a\n")
	m = runBlockAt(t, m, 0)
	before := readFile(t, path)
	for i := 0; i < 3; i++ {
		m = pressKey(m, runeKey('r'))
	}
	if readFile(t, path) != before {
		t.Fatal("a reload rewrote the file")
	}
}

func TestReloadWithoutAStateFileSaysNothingAboutOne(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := resumeViewer(t, nil)
	m = pressKey(m, runeKey('r'))
	if strings.Contains(m.flash, "state file") {
		t.Fatalf("flash = %q", m.flash)
	}
}

// --- sessions are per state file ---

func TestSessionIsKeyedByTheStateFile(t *testing.T) {
	m, path := resumeStateViewer(t)
	runBlockAt(t, m, 0)
	if s, _ := session.Load(resumeFixture, path); s == nil || s.StatePath != path {
		t.Fatalf("no session for the state file: %+v", s)
	}
	if s, _ := session.Load(resumeFixture, ""); s != nil {
		t.Fatal("the run left a session for the case with no state file")
	}
}

func TestSessionOfTwoStateFilesStaysApart(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, pa := withState(t, resumeViewer(t, nil), resumeState)
	b, pb := withState(t, resumeViewer(t, nil), resumeState)
	runBlockAt(t, a, 0)
	runBlockAt(t, b, 1)
	sa, _ := session.Load(resumeFixture, pa)
	sb, _ := session.Load(resumeFixture, pb)
	if sa == nil || sb == nil {
		t.Fatalf("sessions: %v %v", sa, sb)
	}
	if sa.Next != 1 || sb.Next != 2 {
		t.Fatalf("cursors = %d and %d, want 1 and 2", sa.Next, sb.Next)
	}
	if readFile(t, pa) == readFile(t, pb) {
		t.Fatal("the two state files should differ: only the first block exported GREETING")
	}
}

func TestResumedRunReadsValuesFromTheStateFileNotTheSession(t *testing.T) {
	m, path := resumeStateViewer(t)
	m = runBlockAt(t, m, 0)
	m.shutdownInline()
	m.saveSession()

	// Someone changes the value while the viewer is closed.
	if err := os.WriteFile(path, []byte("GREETING=changed while away\nTOKEN=default\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap, err := session.Load(resumeFixture, path)
	if err != nil || snap == nil {
		t.Fatalf("no session: %v", err)
	}
	res := mustLoadDoc(t, resumeFixture)
	resumed := withStateAt(t, NewWithSnapshot(res, nil, snap), path)
	mm, _ := resumed.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	resumed = runBlockAt(t, mm.(Model), 1)
	if got := outputOf(resumed, 1); !strings.Contains(got, "two sees [changed while away] [default]") {
		t.Fatalf("output = %q: the resume used a stale value", got)
	}
	// And the first block's saved output came back.
	if !strings.Contains(outputOf(resumed, 0), "one done") {
		t.Fatal("the saved output was lost")
	}
}

func TestSnapshotNeverHoldsVariableValues(t *testing.T) {
	m, path := stateViewer(t, "NAME=\nCOUNT=\n")
	m = runBlockAt(t, m, 0)
	snapFile, err := session.Path(m.doc.Path, path)
	if err != nil {
		t.Fatal(err)
	}
	data := readFile(t, snapFile)
	if strings.Contains(data, "Ada Lovelace") && !strings.Contains(data, "one: Ada Lovelace") {
		t.Fatalf("the snapshot holds a variable value:\n%s", data)
	}
	for _, key := range []string{"globals:", "overrides:", "absent:"} {
		if strings.Contains(data, key) {
			t.Fatalf("the snapshot has a %q entry:\n%s", key, data)
		}
	}
}

func TestEnvironmentPageNamesTheStateFile(t *testing.T) {
	m, _ := stateViewer(t, "NAME=\n")
	m = gotoEnvPage(m)
	if !strings.Contains(screen(m), "State: run.env") {
		t.Fatalf("the page should name the state file:\n%s", screen(m))
	}
}

// --- ignored exports are reported ---

func TestIgnoredExportIsReportedInTheFooter(t *testing.T) {
	m, _ := stateViewer(t, "NAME=x\n")
	m = runBlockAt(t, m, 3)
	want := "block 4: exported NOT_LISTED is not in the state file (ignored)"
	if m.flash != want {
		t.Fatalf("flash = %q, want %q", m.flash, want)
	}
}

func TestIgnoredExportWithoutAStateFileSaysHowToKeepIt(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p := filepath.Join(t.TempDir(), "state.md")
	if err := os.WriteFile(p, []byte(stateDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newViewerFromDoc(t, 120, 40, p, nil)
	m = runBlockAt(t, m, 0)
	if !strings.Contains(m.flash, "exported NAME is not in the state file (ignored)") ||
		!strings.Contains(m.flash, "run with --state to keep exports") {
		t.Fatalf("flash = %q", m.flash)
	}
}

func TestNoWarningWhenEveryExportIsListed(t *testing.T) {
	m, _ := stateViewer(t, "NAME=\nCOUNT=\n")
	m = runBlockAt(t, m, 0)
	if strings.Contains(m.flash, "not in the state file") {
		t.Fatalf("flash = %q", m.flash)
	}
}

func TestWarningSurvivesTheRerunNotice(t *testing.T) {
	m, _ := stateViewer(t, "NAME=x\n")
	m = runBlockAt(t, m, 3)
	m = runBlockAt(t, m, 3)
	if !strings.Contains(m.flash, "rerun — output replaced") || !strings.Contains(m.flash, "NOT_LISTED is not in the state file") {
		t.Fatalf("flash = %q", m.flash)
	}
}

func TestWarningsAreClearedWhenTheBlockRunsAgain(t *testing.T) {
	m, _ := stateViewer(t, "NAME=x\n")
	m = runBlockAt(t, m, 3)
	if len(m.inline[3].warnings) != 1 {
		t.Fatalf("warnings = %v", m.inline[3].warnings)
	}
	m = runBlockAt(t, m, 3)
	if len(m.inline[3].warnings) != 1 {
		t.Fatalf("a rerun should report its own warning only, got %v", m.inline[3].warnings)
	}
}
